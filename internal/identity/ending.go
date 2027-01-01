package identity

import "time"

// Ending says when, by whom and why a record was revoked. It is empty if that
// happened before this was recorded.
type Ending struct {
	At time.Time `json:"at,omitzero" bson:"at"`
	// By is an actor as in EndSession, or "client" for the app itself.
	By string `json:"by,omitempty" bson:"by,omitempty"`
	// Reason is that of the session if the record ended with it. Otherwise it is
	// "revoked" for the record alone, "access_revoked" with what else the app had,
	// "client_revoked" by the app, "resource_changed" when an API resource lost a
	// scope or was deleted, or "reuse" of a refresh token or code.
	Reason string `json:"reason,omitempty" bson:"reason,omitempty"`
}

// IsZero makes the stores leave out an empty Ending.
func (e Ending) IsZero() bool { return e.At.IsZero() }

// revoke ends a record. One that has already ended keeps how it did.
func (e Ending) revoke(revoked *bool, ended *Ending) {
	if !*revoked {
		*revoked, *ended = true, e
	}
}
