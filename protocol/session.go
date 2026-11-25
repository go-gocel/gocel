package protocol

import (
	"errors"
	"time"
)

// ErrSessionNotFound reports a record the store does not hold.
var ErrSessionNotFound = errors.New("protocol: session not found")

// SessionRecord is what a store needs to know about a persisted conversation:
// the key it is filed under and the timestamps a listing orders and ages by.
type SessionRecord interface {
	SessionID() string
	SessionCreatedAt() time.Time
	SessionUpdatedAt() time.Time
}

// SessionStore persists records. The four operations are the whole of
// durability: read one, write one, remove one, enumerate all.
type SessionStore[T SessionRecord] interface {
	Load(id string) (*T, error)
	Save(rec *T) error
	Delete(id string) (bool, error)
	List() ([]*T, error)
}

// SessionContent is the canonical durable conversation: the transcript, the
// checkpoint that explains a trimmed context, and the timestamps a store
// orders by.
type SessionContent struct {
	ID         string      `json:"id"`
	Messages   []*Message  `json:"messages"`
	Compaction *Compaction `json:"compaction,omitempty"`
	CreatedAt  time.Time   `json:"created_at"`
	UpdatedAt  time.Time   `json:"updated_at"`
}

var _ SessionRecord = SessionContent{}

func (c SessionContent) SessionID() string           { return c.ID }
func (c SessionContent) SessionCreatedAt() time.Time { return c.CreatedAt }
func (c SessionContent) SessionUpdatedAt() time.Time { return c.UpdatedAt }

// NewSessionContent builds an empty conversation with a fresh identity and
// both timestamps set to now.
func NewSessionContent() *SessionContent {
	now := time.Now().UTC()
	return &SessionContent{ID: SessionID(), CreatedAt: now, UpdatedAt: now}
}

// Touch stamps UpdatedAt with the current time.
func (c *SessionContent) Touch() { c.UpdatedAt = time.Now().UTC() }

// StripSystem removes system-role messages from a transcript before it is
// stored. The agent re-injects its system prompt on every run, so storing
// them would duplicate them on every restart.
func StripSystem(msgs []*Message) []*Message {
	out := make([]*Message, 0, len(msgs))
	for _, m := range msgs {
		if m == nil || m.Role == RoleSystem {
			continue
		}
		out = append(out, m)
	}
	return out
}

// Compaction is a durable checkpoint that stands in for the rounds it
// replaced.
type Compaction struct {
	Summary      string `json:"summary"`
	FirstKept    int    `json:"first_kept"`
	TokensBefore int    `json:"tokens_before,omitempty"`
}

// Summarizer turns the rounds being dropped into a checkpoint summary.
type Summarizer func(messages []*Message, previous string) (string, error)
