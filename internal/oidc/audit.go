package oidc

import (
	"context"

	"github.com/prasenjit-net/openid-connect-server/internal/identity"
)

func (s *Service) auditTokenRevoke(ctx context.Context, tx identity.Tx, actor identity.AuditParty, client identity.ClientRecord, userID, detail string) {
	if userID != "" {
		detail += " of " + identity.AuditUserByID(tx, userID).Name
	}
	identity.Audit(ctx, tx, s.Now(), identity.AuditEntry{Action: identity.AuditTokenRevoke, Actor: actor, Target: identity.AuditClient(client), Detail: detail})
}
