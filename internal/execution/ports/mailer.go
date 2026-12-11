package ports

import (
	"context"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
)

// Mailer sends email. A refusal that retrying cannot fix is a permanent error, and no error
// repeats an address or the content of the message.
type Mailer interface {
	Send(ctx context.Context, message domain.Message) error
}
