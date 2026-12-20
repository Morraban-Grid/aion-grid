//go:build integration

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// userToken is a token of a dashboard user, as the login of spec 041 will give.
func userToken(t *testing.T, id, role string) string {
	t.Helper()
	return tokenWith(t, "dashboard", "", func(c jwt.MapClaims) { c["sub"], c["role"] = id, role })
}

func usersCall(t *testing.T, method, base, path, token, body string) (int, string) {
	t.Helper()
	request, err := http.NewRequest(method, base+"/api/v1/users"+path, strings.NewReader(body))
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	content, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	return response.StatusCode, string(content)
}

func userID(t *testing.T, body string) string {
	t.Helper()
	var user struct{ ID string }
	require.NoError(t, json.Unmarshal([]byte(body), &user))
	return user.ID
}

// AC-040-04, AC-040-05, AC-040-06, AC-040-07, AC-040-08, AC-040-09, AC-040-10, AC-040-11
func TestAC_040_Users(t *testing.T) {
	rig := newRelayRig(t)
	values := rig.values(nil)
	const password = "a very long passphrase"
	useConsole(t, &fakeConsole{line: password})
	command := func(email string) (int, string) {
		var stdout, stderr bytes.Buffer
		code := run(t.Context(), []string{"admin", "create", "--email", email}, lookup(values), &stdout, &stderr)
		return code, stdout.String() + stderr.String()
	}
	code, out := command("Root@Example.com")
	require.Equal(t, 0, code, out)
	assert.Contains(t, out, "admin user created: ")

	// AC-063-04: with --if-missing an email that exists is left as it is.
	var again bytes.Buffer
	assert.Equal(t, 0, run(t.Context(), []string{"admin", "create", "--email", "root@example.com", "--if-missing"},
		lookup(values), &again, &again), again.String())
	assert.Contains(t, again.String(), "admin user already exists")
	code, out = command("root@example.com")
	assert.Equal(t, 1, code, out)
	assert.NotContains(t, out, password)
	code, out = command("root@example.com")
	assert.Equal(t, 1, code)
	assert.Contains(t, out, "already exists")
	code, out = command("not-an-email")
	assert.Equal(t, 1, code)
	assert.Contains(t, out, "email must be")
	root := rig.text(t, `select id::text from users`)
	assert.Equal(t, "admin:true", rig.text(t, `select role || ':' || active::text from users`))
	assert.True(t, strings.HasPrefix(rig.text(t, `select password_hash from users`), "$argon2id$"))

	api, logs := startAPI(t, values)
	token := userToken(t, root, "admin")

	status, body := usersCall(t, "POST", api, "", token, `{"email":"second@example.com","password":"`+password+`","role":"viewer"}`)
	require.Equal(t, 201, status, body)
	second := userID(t, body)
	assert.NotContains(t, body, "argon2")
	status, body = usersCall(t, "POST", api, "", token, `{"email":"SECOND@example.com","password":"`+password+`","role":"viewer"}`)
	assert.Equal(t, 409, status, body)
	status, body = usersCall(t, "GET", api, "?limit=1", token, "")
	require.Equal(t, 200, status, body)
	var page struct {
		Items      []struct{ Email string }
		NextCursor string `json:"next_cursor"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &page))
	assert.Equal(t, "second@example.com", page.Items[0].Email)
	status, body = usersCall(t, "GET", api, "?limit=1&cursor="+page.NextCursor, token, "")
	assert.Equal(t, 200, status, body)
	assert.Contains(t, body, "Root@Example.com")

	// Who may not: a machine client, a viewer, a user that is not there.
	for _, refused := range []string{fullToken(t), userToken(t, second, "viewer"), userToken(t, second, "admin")} {
		status, body = usersCall(t, "GET", api, "", refused, "")
		assert.Equal(t, 403, status, body)
	}
	status, _ = usersCall(t, "GET", api, "", "nothing", "")
	assert.Equal(t, 401, status)

	status, body = usersCall(t, "PATCH", api, "/"+root, token, `{"active":false}`)
	assert.Equal(t, 409, status, body)

	// Two admins who demote each other at once: one of them stays.
	status, body = usersCall(t, "PATCH", api, "/"+second, token, `{"role":"admin"}`)
	require.Equal(t, 200, status, body)
	race := func(pairs [2][2]string, want []int) {
		results := make([]int, 2)
		var wg sync.WaitGroup
		for i, pair := range pairs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				results[i], _ = usersCall(t, "PATCH", api, "/"+pair[1], userToken(t, pair[0], "admin"), `{"role":"viewer"}`)
			}()
		}
		wg.Wait()
		assert.ElementsMatch(t, want, results)
		assert.Equal(t, "1", rig.text(t, `select count(*)::text from users where role = 'admin' and active`))
		_, err := rig.pool.Exec(t.Context(), `update users set role = 'admin'`)
		require.NoError(t, err)
	}
	for range 10 {
		// Each demotes the other: the second one is no longer an admin when its turn comes.
		race([2][2]string{{root, second}, {second, root}}, []int{200, 403})
		// Each demotes themselves: the second one would remove the last admin.
		race([2][2]string{{root, root}, {second, second}}, []int{200, 409})
	}

	assert.Equal(t, "cli:created::admin", rig.text(t,
		`select actor || ':' || action || ':' || coalesce(from_state, '') || ':' || to_state from audit_log
		 where entity = 'user' and entity_id = $1 order by at, id limit 1`, root))
	assert.Equal(t, "created,role_changed", rig.text(t,
		`select string_agg(action, ',' order by at, id) from (select * from audit_log where entity = 'user' and entity_id = $1
		 order by at, id limit 2) as first`, second))
	for _, hidden := range []string{password, "argon2", "example.com"} {
		assert.NotContains(t, strings.ToLower(logs.String()), hidden)
		assert.Equal(t, "0", rig.text(t,
			`select count(*)::text from audit_log a where position($1 in lower(a::text)) > 0`, hidden))
	}
}
