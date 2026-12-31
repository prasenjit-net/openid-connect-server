package identity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"
)

// ActivityRecord is an explicit administrative projection. It excludes raw
// credentials, their hashes, browser bindings, state, nonce and PKCE material.
type ActivityRecord struct {
	GrantType        string     `json:"grantType,omitempty"`
	Audience         string     `json:"audience,omitempty"`
	SubjectKind      string     `json:"subjectKind,omitempty"`
	FamilyID         string     `json:"familyId,omitempty"`
	AbsoluteExpiry   *time.Time `json:"absoluteExpiry,omitempty"`
	IdleExpiry       *time.Time `json:"idleExpiry,omitempty"`
	ID               string     `json:"id"`
	Kind             string     `json:"kind"`
	Status           string     `json:"status"`
	ClientID         string     `json:"clientId"`
	ClientName       string     `json:"clientName"`
	UserID           string     `json:"userId,omitempty"`
	UserName         string     `json:"userName,omitempty"`
	UserEmail        string     `json:"userEmail,omitempty"`
	Scopes           []string   `json:"scopes"`
	CreatedAt        *time.Time `json:"createdAt"`
	ExpiresAt        *time.Time `json:"expiresAt"`
	IDTokenExpiresAt *time.Time `json:"idTokenExpiresAt,omitempty"`
	CanRevoke        bool       `json:"canRevoke"`
	// Renewed counts how often a refresh token has been replaced by its
	// successor, the last time at RenewedAt.
	Renewed   int        `json:"renewed,omitempty"`
	RenewedAt *time.Time `json:"renewedAt,omitempty"`
	// SessionID is the browser session that the record belongs to.
	SessionID string `json:"sessionId,omitempty"`
	// EndedAt, EndedBy and Reason say how a record ended before its time was up,
	// if known. The reason is as in Ending.
	EndedAt *time.Time    `json:"endedAt,omitempty"`
	EndedBy *SessionEnder `json:"endedBy,omitempty"`
	Reason  string        `json:"reason,omitempty"`
	// CameFrom are the records that made this one possible, as far as they are
	// still there. LedTo counts the records that have this one in theirs.
	CameFrom []ActivityLink `json:"cameFrom,omitempty"`
	LedTo    int            `json:"ledTo,omitempty"`
}

// ActivityLink points to another activity record.
type ActivityLink struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}
type ActivityOptions struct {
	Query, Status, GrantType, Audience string
	// RefreshDisabled says that refresh tokens do not work on this server.
	RefreshDisabled bool
	Page            int
}
type ActivityList struct {
	Records  []ActivityRecord `json:"records"`
	Total    int              `json:"total"`
	Page     int              `json:"page"`
	PageSize int              `json:"pageSize"`
}
type ActivityCounts struct {
	Total     int `json:"total"`
	Active    int `json:"active"`
	Revoked   int `json:"revoked"`
	Expired   int `json:"expired"`
	Completed int `json:"completed"`
	Refused   int `json:"refused"`
	Consumed  int `json:"consumed"`
}
type ActivityOverview struct {
	Sessions    map[string]int            `json:"sessions"`
	GeneratedAt time.Time                 `json:"generatedAt"`
	Users       int                       `json:"users"`
	Clients     int                       `json:"clients"`
	Counts      map[string]ActivityCounts `json:"counts"`
	Recent      []ActivityRecord          `json:"recent"`
	// BrokenClients cannot sign anybody in with their current settings.
	BrokenClients []ClientName `json:"brokenClients"`
	// FailedLogouts counts the sign-out notices given up on in the last day.
	FailedLogouts int `json:"failedLogouts"`
	// TokenReuse counts the used refresh tokens and codes that came back in the
	// last day. Someone may have copied them.
	TokenReuse int `json:"tokenReuse"`
}
type ClientName struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

var ErrActivityNotActive = errors.New("Only active items can be revoked. Consumed, completed, refused, or expired items cannot be revoked.")

var activityKinds = []string{"transactions", "codes", "tokens", "consents", "refresh"}

func validActivityKind(kind string) bool {
	for _, k := range activityKinds {
		if k == kind {
			return true
		}
	}
	return false
}
func activityID(kind, key string) string {
	hash := sha256.Sum256([]byte("admin-activity|" + kind + "|" + key))
	return hex.EncodeToString(hash[:])
}
func activityTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// activityStatus puts use before revocation: nothing revoked can be used
// afterwards, and signing out revokes what a sign-in has already used up.
func activityStatus(revoked, consumed bool, expires, now time.Time, used string) string {
	if consumed {
		return used
	}
	if revoked {
		return "revoked"
	}
	if !now.Before(expires) {
		return "expired"
	}
	return "active"
}
func activityRecords(tx ReadTx, now time.Time, resources []Resource) ([]ActivityRecord, error) {
	out := []ActivityRecord{}
	users := map[string]User{}
	for _, u := range tx.Users() {
		users[u.ID] = u
	}
	clients := map[string]ClientRecord{}
	for _, c := range tx.Clients() {
		clients[c.ID] = c
	}
	approved, requests := map[string]bool{}, map[string]string{} // by request, and by code
	codes := tx.ListAuthorizationCodes()
	for _, r := range codes {
		approved[r.TransactionID] = true
		requests[r.Hash] = r.TransactionID
	}
	appendRecord := func(kind, key, clientID, userID, status string, scopes []string, created, expires time.Time, canRevoke bool, idExpiry time.Time) {
		user := users[userID]
		client := clients[clientID]
		out = append(out, ActivityRecord{ID: activityID(kind, key), Kind: kind, Status: status, ClientID: clientID, ClientName: client.Metadata.text("client_name"), UserID: userID, UserName: user.Name, UserEmail: user.Email, Scopes: append([]string{}, scopes...), CreatedAt: activityTime(created), ExpiresAt: activityTime(expires), IDTokenExpiresAt: activityTime(idExpiry), CanRevoke: canRevoke})
	}
	// addOrigins links the last record to those before it, first the oldest.
	addOrigins := func(session, request, code, family, consent string) {
		row := &out[len(out)-1]
		row.SessionID = session
		row.CameFrom = []ActivityLink{{"transactions", activityID("transactions", request)}, {"codes", activityID("codes", code)}, {"refresh", activityID("refresh", family)}, {"consents", activityID("consents", consent)}}
	}
	// addEnding says how the last record ended before its time was up. Signing
	// out also revokes what had run out already, which has only expired.
	addEnding := func(e Ending) {
		row := &out[len(out)-1]
		if row.Status != "revoked" || e.IsZero() {
			return
		}
		late := row.ExpiresAt != nil && !e.At.Before(*row.ExpiresAt)
		if late || e.Reason == "expired" { // the latter with its session
			row.Status = "expired"
		}
		if !late {
			row.EndedAt, row.EndedBy, row.Reason = &e.At, endedBy(userIn(users), e.By, e.Reason, row.UserID, true), e.Reason
		}
	}
	for _, r := range tx.ListAuthzTransactions() {
		answer := "completed"
		// Earlier versions did not store the approval, but a code proves it.
		if !r.ConsentGranted && !approved[r.ID] {
			answer = "refused"
		}
		status := activityStatus(r.Revoked, r.Consumed, r.ExpiresAt, now, answer)
		appendRecord("transactions", r.ID, r.ClientID, r.UserID, status, r.Scopes, r.CreatedAt, r.ExpiresAt, status == "active", time.Time{})
		out[len(out)-1].SessionID = r.OPSessionID
		addEnding(r.Ended)
	}
	for _, r := range codes {
		status := activityStatus(r.Revoked, r.Consumed, r.ExpiresAt, now, "consumed")
		appendRecord("codes", r.Hash, r.ClientID, r.UserID, status, r.Scopes, r.CreatedAt, r.ExpiresAt, status == "active", time.Time{})
		addOrigins(r.OPSessionID, r.TransactionID, "", "", consentID(r.UserID, r.ClientID))
		addEnding(r.Ended)
	}
	for _, r := range tx.ListAccessTokens() {
		status := activityStatus(r.Revoked, false, r.ExpiresAt, now, "")
		active, err := AccessTokenActive(tx, r, now, resources)
		if err != nil {
			return nil, err
		}
		if status == "active" && !active {
			status = "expired"
		}
		appendRecord("tokens", r.Hash, r.ClientID, r.UserID, status, r.Scopes, r.IssuedAt, r.ExpiresAt, status == "active", r.IDTokenExpiresAt)
		addOrigins(r.OPSessionID, requests[r.CodeHash], r.CodeHash, r.FamilyID, consentID(r.UserID, r.ClientID))
		addEnding(r.Ended)
		row := &out[len(out)-1]
		row.GrantType = r.GrantType
		row.Audience = r.Audience
		row.SubjectKind = r.SubjectKind
		row.FamilyID = r.FamilyID
	}
	// Each use of a refresh token replaces it, so what lasts is its family.
	families := map[string][]RefreshToken{}
	for _, r := range tx.ListRefreshTokens() {
		families[r.FamilyID] = append(families[r.FamilyID], r)
	}
	for _, f := range tx.ListRefreshFamilies() {
		if len(families[f.ID]) == 0 {
			continue
		}
		latest := slices.MaxFunc(families[f.ID], func(a, b RefreshToken) int {
			switch {
			case a.Consumed == b.Consumed:
				return a.IssuedAt.Compare(b.IssuedAt)
			case a.Consumed:
				return -1
			}
			return 1
		})
		expiry := f.AbsoluteExpiry
		if f.IdleExpiry.Before(expiry) {
			expiry = f.IdleExpiry
		}
		status := activityStatus(f.Revoked, false, expiry, now, "")
		active, err := RefreshFamilyActive(tx, f, now)
		if err != nil {
			return nil, err
		}
		if status == "active" && !active {
			status = "expired"
		}
		appendRecord("refresh", f.ID, f.ClientID, f.UserID, status, latest.Scopes, f.CreatedAt, expiry, status == "active", time.Time{})
		addOrigins(f.OPSessionID, requests[f.CodeHash], f.CodeHash, "", consentID(f.UserID, f.ClientID))
		addEnding(f.Ended)
		row := &out[len(out)-1]
		row.GrantType = "refresh_token"
		row.Audience = f.Audience
		row.SubjectKind = "user"
		row.FamilyID = f.ID
		row.AbsoluteExpiry = activityTime(f.AbsoluteExpiry)
		row.IdleExpiry = activityTime(f.IdleExpiry)
		if row.Renewed = len(families[f.ID]) - 1; row.Renewed > 0 {
			row.RenewedAt = activityTime(latest.IssuedAt)
		}
	}
	for _, r := range tx.ListConsents() {
		status := "active"
		if r.Revoked {
			status = "revoked"
		} else if c, ok := clients[r.ClientID]; !ok || c.UpdatedAt.UnixNano() != r.PolicyRevision {
			status = "expired"
		}
		appendRecord("consents", r.ID, r.ClientID, r.UserID, status, r.Scopes, r.GrantedAt, time.Time{}, status == "active", time.Time{})
		addEnding(r.Ended)
	}
	linkRecords(out)
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].CreatedAt, out[j].CreatedAt
		if a == nil && b != nil {
			return false
		}
		if a != nil && b == nil {
			return true
		}
		if a != nil && b != nil && !a.Equal(*b) {
			return a.After(*b)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// linkRecords drops the origins that are not there, or not anymore, and counts
// for each record what it led to.
func linkRecords(records []ActivityRecord) {
	known, ledTo := map[string]bool{}, map[string]int{}
	for _, r := range records {
		known[r.ID] = true
	}
	for i := range records {
		r := &records[i]
		r.CameFrom = slices.DeleteFunc(r.CameFrom, func(l ActivityLink) bool { return !known[l.ID] })
		for _, l := range r.CameFrom {
			ledTo[l.ID]++
		}
	}
	for i := range records {
		records[i].LedTo = ledTo[records[i].ID]
	}
}

// matches reports whether every word of a search is in the record. The ID of a
// record also finds what it led to, and that of a session all its records.
func (r ActivityRecord) matches(query string) bool {
	fields := []string{r.ID, r.ClientID, r.ClientName, r.UserID, r.UserName, r.UserEmail, r.GrantType, r.Audience, r.FamilyID, r.SessionID}
	for _, l := range r.CameFrom {
		fields = append(fields, l.ID)
	}
	return matchesWords(query, fields...)
}

// Activity lists the records of one kind, or of all kinds if it is empty, the
// newest first. One that was searched for by its ID comes before what it led to.
func (s *Service) Activity(ctx context.Context, hash, kind string, opts ActivityOptions) (ActivityList, error) {
	result := ActivityList{Records: []ActivityRecord{}, Page: opts.Page, PageSize: 10}
	if result.Page < 1 {
		result.Page = 1
	}
	err := s.store.Read(ctx, func(tx ReadTx) error {
		if _, err := s.principal(tx, hash, true); err != nil {
			return err
		}
		if kind != "" && !validActivityKind(kind) {
			return ErrNotFound
		}
		switch opts.Status {
		case "", "active", "revoked", "expired", "completed", "refused", "consumed":
		default:
			return ValidationError("Invalid activity status.")
		}
		rows := []ActivityRecord{}
		records, err := activityRecords(tx, s.now(), s.oauthResources)
		if err != nil {
			return err
		}
		for _, r := range records {
			if (opts.GrantType != "" && r.GrantType != opts.GrantType) || (opts.Audience != "" && r.Audience != opts.Audience) {
				continue
			}
			if (kind != "" && r.Kind != kind) || (opts.Status != "" && r.Status != opts.Status) {
				continue
			}
			if !r.matches(opts.Query) {
				continue
			}
			rows = append(rows, r)
		}
		// A search by ID is for that record, however much it led to since.
		if i := slices.IndexFunc(rows, func(r ActivityRecord) bool { return r.ID == strings.TrimSpace(opts.Query) }); i > 0 {
			asked := rows[i]
			rows = slices.Insert(slices.Delete(rows, i, i+1), 0, asked)
		}
		result.Total = len(rows)
		pages := (len(rows) + 9) / 10
		if pages < 1 {
			pages = 1
		}
		if result.Page > pages {
			result.Page = pages
		}
		start := (result.Page - 1) * 10
		end := start + 10
		if end > len(rows) {
			end = len(rows)
		}
		result.Records = rows[start:end]
		return nil
	})
	return result, err
}
func (s *Service) ActivityOverview(ctx context.Context, hash string) (ActivityOverview, error) {
	result := ActivityOverview{Counts: map[string]ActivityCounts{}, Recent: []ActivityRecord{}, BrokenClients: []ClientName{}}
	err := s.store.Read(ctx, func(tx ReadTx) error {
		if _, err := s.principal(tx, hash, true); err != nil {
			return err
		}
		result.Sessions = map[string]int{"op-sessions": 0, "app-sessions": 0, "logout-events": len(tx.ListLogoutDeliveries())}
		for _, v := range tx.ListSessions() {
			if v.EndedAt.IsZero() && s.now().Before(v.ExpiresAt) {
				result.Sessions["op-sessions"]++
			}
		}
		for _, v := range tx.ListAppSessions() {
			if v.EndedAt.IsZero() && SessionActive(tx, v.OPSessionID, s.now()) {
				result.Sessions["app-sessions"]++
			}
		}
		result.GeneratedAt = s.now()
		result.Users = len(tx.Users())
		for _, c := range tx.Clients() {
			result.Clients++
			if !RuntimeClient(c).Compatible {
				result.BrokenClients = append(result.BrokenClients, ClientName{ID: c.ID, Name: c.DisplayName()})
			}
		}
		for _, d := range tx.ListLogoutDeliveries() {
			if d.Status == "failed" && result.GeneratedAt.Sub(d.UpdatedAt) < 24*time.Hour {
				result.FailedLogouts++
			}
		}
		var err error
		if result.TokenReuse, err = tx.CountAuditEntries(AuditFilter{Action: AuditTokenReuse, From: result.GeneratedAt.Add(-24 * time.Hour)}); err != nil {
			return err
		}
		for _, kind := range activityKinds {
			result.Counts[kind] = ActivityCounts{}
		}
		records, err := activityRecords(tx, result.GeneratedAt, s.oauthResources)
		if err != nil {
			return err
		}
		for _, r := range records {
			c := result.Counts[r.Kind]
			c.Total++
			switch r.Status {
			case "active":
				c.Active++
			case "revoked":
				c.Revoked++
			case "expired":
				c.Expired++
			case "completed":
				c.Completed++
			case "refused":
				c.Refused++
			case "consumed":
				c.Consumed++
			}
			result.Counts[r.Kind] = c
		}
		if len(records) > 10 {
			records = records[:10]
		}
		result.Recent = records
		return nil
	})
	return result, err
}

// Revocation shares the protocol issuance transaction boundary. Revoking a
// transaction/code cascades to its issued tokens; consent revocation cancels
// all currently stored grants for that user/client, including pending requests.
func (s *Service) RevokeActivity(ctx context.Context, hash, kind, id string) error {
	return s.store.Write(ctx, func(tx Tx) error { return s.revokeActivity(ctx, tx, hash, kind, id) })
}

func (s *Service) revokeActivity(ctx context.Context, tx Tx, hash, kind, id string) error {
	p, err := s.principal(tx, hash, true)
	if err != nil {
		return err
	}
	// Recheck lifecycle under the same lock as issuance and revocation.
	// Lists and mutations deliberately use the same eligibility projection.
	now := s.now()
	if kind == "access" || kind == "offline" {
		return s.endAccess(ctx, tx, p, kind, id, now)
	}
	if !validActivityKind(kind) {
		return ErrNotFound
	}
	found := false
	records, err := activityRecords(tx, now, s.oauthResources)
	if err != nil {
		return err
	}
	for _, record := range records {
		if record.Kind == kind && record.ID == id {
			if record.Status == "revoked" {
				return nil
			} // idempotent retry
			if !record.CanRevoke {
				return ErrActivityNotActive
			}
			found = true
			s.auditRevocation(ctx, tx, AuditUser(p.User), record)
			break
		}
	}
	if !found {
		return ErrNotFound
	}
	end := Ending{now, p.User.ID, "revoked"}
	switch kind {
	case "refresh":
		for _, f := range tx.ListRefreshFamilies() {
			if activityID(kind, f.ID) == id {
				tx.RevokeRefreshFamily(f.ID, end)
				return nil
			}
		}
	case "tokens":
		for _, r := range tx.ListAccessTokens() {
			if activityID(kind, r.Hash) == id {
				tx.RevokeAccessToken(r.Hash, end)
				return nil
			}
		}
	case "codes":
		for _, r := range tx.ListAuthorizationCodes() {
			if activityID(kind, r.Hash) == id {
				revokeUnusedCode(tx, r, end)
				return nil
			}
		}
	case "transactions":
		for _, r := range tx.ListAuthzTransactions() {
			if activityID(kind, r.ID) == id {
				end.revoke(&r.Revoked, &r.Ended)
				tx.SaveAuthzTransaction(r)
				for _, c := range tx.ListAuthorizationCodes() {
					if c.TransactionID == r.ID {
						revokeUnusedCode(tx, c, end)
					}
				}
				return nil
			}
		}
	case "consents":
		for _, r := range tx.ListConsents() {
			if activityID(kind, r.ID) == id {
				return endClientAccess(tx, r.UserID, r.ClientID, Ending{now, p.User.ID, "access_revoked"})
			}
		}
	}
	return ErrNotFound
}
