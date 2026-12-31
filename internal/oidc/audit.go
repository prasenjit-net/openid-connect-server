package oidc

import (
	"context"

	"github.com/prasenjit-net/openid-connect-server/internal/identity"
)

func (s *Service) auditTokenRevoke(ctx context.Context, tx identity.Tx, actor identity.AuditParty, client identity.ClientRecord, userID, detail string) {
	s.auditToken(ctx, tx, identity.AuditTokenRevoke, actor, client, userID, detail)
}

// auditTokenReuse records that a used credential came back, so that this server
// ended the access it had given.
func (s *Service) auditTokenReuse(ctx context.Context, tx identity.Tx, client identity.ClientRecord, userID, credential string) {
	s.auditToken(ctx, tx, identity.AuditTokenReuse, identity.AuditSystem(), client, userID, credential+" reuse detected; tokens")
}

func (s *Service) auditToken(ctx context.Context, tx identity.Tx, action identity.AuditAction, actor identity.AuditParty, client identity.ClientRecord, userID, detail string) {
	if userID != "" {
		detail += " of " + identity.AuditUserByID(tx, userID).Name
	}
	identity.Audit(ctx, tx, s.Now(), identity.AuditEntry{Action: action, Actor: actor, Target: identity.AuditClient(client), Detail: detail})
}
