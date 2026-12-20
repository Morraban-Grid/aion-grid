package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/term"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	auditpg "github.com/Morraban-Grid/aion-grid/internal/audit/adapters/postgres"
	"github.com/Morraban-Grid/aion-grid/internal/identity"
	identitypg "github.com/Morraban-Grid/aion-grid/internal/identity/adapters/postgres"
	"github.com/Morraban-Grid/aion-grid/internal/shared/config"
	"github.com/Morraban-Grid/aion-grid/internal/shared/database"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

func isAdminCreate(args []string) bool {
	return len(args) >= 2 && args[0] == "admin" && args[1] == "create"
}

// adminOptions reads the options of `admin create`. A password is never an option.
func adminOptions(args []string) (email string, ifMissing, ok bool) {
	flags := flag.NewFlagSet("admin create", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	address := flags.String("email", "", "")
	missing := flags.Bool("if-missing", false, "")
	if flags.Parse(args) != nil || flags.NArg() != 0 || *address == "" {
		return "", false, false
	}
	return *address, *missing, true
}

// console is where the password comes from.
type console interface {
	// Interactive reports whether there is a person at a terminal.
	Interactive() bool
	// Secret asks for a text without showing it.
	Secret(ctx context.Context, prompt string) (string, error)
	// Line reads one line of the standard input.
	Line() (string, error)
}

// passwordConsole is replaced by the tests.
var passwordConsole console = terminal{input: os.Stdin, prompts: os.Stderr}

type terminal struct {
	input   *os.File
	prompts io.Writer
}

func (t terminal) Interactive() bool { return term.IsTerminal(int(t.input.Fd())) }

func (t terminal) Secret(ctx context.Context, prompt string) (string, error) {
	descriptor := int(t.input.Fd())
	state, err := term.GetState(descriptor)
	if err != nil {
		return "", fmt.Errorf("read the terminal: %w", err)
	}
	_, _ = fmt.Fprint(t.prompts, prompt)
	defer func() { _, _ = fmt.Fprintln(t.prompts) }()
	type answer struct {
		text []byte
		err  error
	}
	answers := make(chan answer, 1)
	go func() {
		text, err := term.ReadPassword(descriptor)
		answers <- answer{text, err}
	}()
	select {
	case a := <-answers:
		return string(a.text), a.err
	case <-ctx.Done():
		// Without this an interrupted command would leave the terminal without echo.
		_ = term.Restore(descriptor, state)
		return "", ctx.Err()
	}
}

func (t terminal) Line() (string, error) { return readLine(t.input) }

// readLine reads the first line, without its end of line. It reads no more than a password needs.
func readLine(input io.Reader) (string, error) {
	line, err := bufio.NewReader(io.LimitReader(input, 4096)).ReadString('\n')
	if err != nil && (!errors.Is(err, io.EOF) || line == "") {
		return "", fmt.Errorf("read the password from the standard input: %w", err)
	}
	return strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r"), nil
}

func askPassword(ctx context.Context, from console) (string, error) {
	if !from.Interactive() {
		return from.Line()
	}
	first, err := from.Secret(ctx, "Password: ")
	if err != nil {
		return "", err
	}
	second, err := from.Secret(ctx, "Repeat the password: ")
	if err != nil {
		return "", err
	}
	if first != second {
		return "", errors.New("the two passwords are not the same")
	}
	return first, nil
}

// userAudit writes the changes of the users to the audit log. It lives here because the audit
// module imports identity, so identity cannot import it.
type userAudit struct{ log *audit.Module }

func (a userAudit) Record(ctx context.Context, entry identity.AuditEntry) error {
	return a.log.Record(ctx, audit.Entry{
		Entity: "user", EntityID: entry.UserID, Action: entry.Action,
		FromState: entry.From, ToState: entry.To, Actor: entry.Actor,
	})
}

func newUsers(pool *pgxpool.Pool) *identity.Users {
	repository := identitypg.NewRepository(pool)
	clock, ids := kernel.SystemClock{}, kernel.UUIDv7Generator{}
	return identity.NewUsers(identity.UsersDependencies{
		Repository: repository, Transactor: repository,
		Audit: userAudit{audit.New(auditpg.NewRepository(pool), clock, ids)}, Clock: clock, IDs: ids,
	})
}

// createAdmin is `aion admin create` (FR-041).
func createAdmin(ctx context.Context, email string, ifMissing bool, lookup func(string) (string, bool), stdout io.Writer) error {
	url, _ := lookup("AION_DATABASE_URL")
	if url == "" {
		return errors.New("AION_DATABASE_URL: expected a value")
	}
	password, err := askPassword(ctx, passwordConsole)
	if err != nil {
		return err
	}
	pool, err := database.NewPostgres(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	id, err := newUsers(pool).CreateAdmin(ctx, email, password)
	// The only conflict of a new user is its email (AC-063-04).
	var refused *kernel.Error
	if ifMissing && errors.As(err, &refused) && refused.Kind == kernel.KindConflict {
		_, _ = fmt.Fprintln(stdout, "admin user already exists")
		return nil
	}
	if err != nil {
		return describe(err)
	}
	_, _ = fmt.Fprintf(stdout, "admin user created: %s\n", id)
	return nil
}

// registerDashboard is `aion admin dashboard-client` (ADR-0138).
func registerDashboard(ctx context.Context, lookup func(string) (string, bool), stdout io.Writer) error {
	auth, err := config.LoadAuth(lookup)
	if err != nil {
		return err
	}
	if err := identity.RegisterDashboard(ctx, auth.HydraAdminURL, auth.DashboardURL, auth.Audience); err != nil {
		return describe(err)
	}
	_, _ = fmt.Fprintf(stdout, "dashboard client registered for %s\n", auth.DashboardURL)
	return nil
}

// newUserRepository returns the users for the roles that only read them.
func newUserRepository(pool *pgxpool.Pool) identity.UserRepository {
	return identitypg.NewRepository(pool)
}

// describe adds the wrong fields to an error, for a person who reads it on a terminal.
func describe(err error) error {
	var wrong *kernel.Error
	if !errors.As(err, &wrong) || len(wrong.Fields) == 0 {
		return err
	}
	parts := make([]string, len(wrong.Fields))
	for i, field := range wrong.Fields {
		parts[i] = field.Field + " " + field.Message
	}
	return fmt.Errorf("%s: %s", wrong.Message, strings.Join(parts, "; "))
}
