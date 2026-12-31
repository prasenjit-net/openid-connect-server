package identity

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

// Access is what an app can do for one person, or what a service can do at one
// API, as far as this server knows.
type Access struct {
	ID         string `json:"id"`
	ClientID   string `json:"clientId"`
	ClientName string `json:"clientName"`
	UserID     string `json:"userId,omitempty"`
	UserName   string `json:"userName,omitempty"`
	UserEmail  string `json:"userEmail,omitempty"`
	// Audience is the API that a service uses. It is empty for people.
	Audience string `json:"audience,omitempty"`
	// Active says whether there is any access now.
	Active bool `json:"active"`
	// LastAt is when the person last signed in to the app or approved it, or
	// when the service last got a token.
	LastAt *time.Time `json:"lastAt"`
	// Approval is the person's consent, even if it no longer counts.
	Approval *ActivityRecord `json:"approval,omitempty"`
	// Session is the newest browser session with the app that is still open,
	// or else the one that ended last. Sessions counts the open ones.
	Session  *AccessSession `json:"session,omitempty"`
	Sessions int            `json:"sessions"`
	// Refresh holds the live refresh tokens, the longest-lasting first. They
	// are the app's offline access, which outlives the session.
	Refresh []ActivityRecord `json:"refresh"`
	// EndedRefresh is the refresh token that was revoked last, if no other is live.
	EndedRefresh *ActivityRecord `json:"endedRefresh,omitempty"`
	// Tokens counts the live access tokens, of which Token is the newest.
	Tokens int             `json:"tokens"`
	Token  *ActivityRecord `json:"token,omitempty"`
}

// AccessSession is a person's session with an app, in one browser. ID is that
// of the browser's provider session, which also sets when it expires.
type AccessSession struct {
	ID        string        `json:"id"`
	Device    string        `json:"device,omitempty"`
	StartedAt time.Time     `json:"startedAt"`
	ExpiresAt *time.Time    `json:"expiresAt,omitempty"`
	EndedAt   *time.Time    `json:"endedAt,omitempty"`
	Reason    string        `json:"reason,omitempty"`
	EndedBy   *SessionEnder `json:"endedBy,omitempty"`
}

// AccessOptions narrows AccessList. Subject is "user" for people, "client" for
// services, or empty for both. Show is empty for access that exists now,
// "approved" for people who have only an approval left, or "all". ID selects an
// entry. Refresh tokens give no access while RefreshDisabled.
type AccessOptions struct {
	Query, Subject, Show, ID string
	RefreshDisabled          bool
	Page                     int
}

// AccessPage lists one page. Selected is the entry with the ID that was asked
// for, also when the list leaves it out, such as after its access has ended.
type AccessPage struct {
	Access   []Access `json:"access"`
	Selected *Access  `json:"selected,omitempty"`
	Total    int      `json:"total"`
	Page     int      `json:"page"`
	PageSize int      `json:"pageSize"`
}

// AccessList says who and what has access, the latest sign-in first.
func (s *Service) AccessList(ctx context.Context, hash string, opts AccessOptions) (AccessPage, error) {
	result := AccessPage{Access: []Access{}, Page: max(opts.Page, 1), PageSize: 10}
	err := s.store.Read(ctx, func(tx ReadTx) error {
		if _, err := s.principal(tx, hash, true); err != nil {
			return err
		}
		if !slices.Contains([]string{"", "user", "client"}, opts.Subject) {
			return ValidationError("Subject must be user or client.")
		}
		if !slices.Contains([]string{"", "approved", "all"}, opts.Show) {
			return ValidationError("Show must be approved or all.")
		}
		all, err := s.accesses(tx, s.now(), opts.RefreshDisabled)
		if err != nil {
			return err
		}
		if i := slices.IndexFunc(all, func(a Access) bool { return a.ID == opts.ID }); i >= 0 {
			selected := all[i]
			result.Selected = &selected
		}
		all = slices.DeleteFunc(all, func(a Access) bool {
			switch {
			case opts.Subject != "" && (a.Audience != "") != (opts.Subject == "client"),
				opts.Show == "" && !a.Active,
				opts.Show == "approved" && (a.Active || !a.approved()):
				return true
			}
			return !matchesWords(opts.Query, a.ClientID, a.ClientName, a.UserID, a.UserName, a.UserEmail, a.Audience)
		})
		result.Total = len(all)
		result.Page = min(result.Page, max(1, (len(all)+9)/10))
		start := (result.Page - 1) * 10
		result.Access = all[start:min(start+10, len(all))]
		return nil
	})
	return result, err
}

func (a Access) approved() bool { return a.Approval != nil && a.Approval.Status == "active" }

// matchesWords reports whether every word of a search is in one of the fields.
func matchesWords(query string, fields ...string) bool {
	text := strings.ToLower(strings.Join(fields, "\n"))
	for _, word := range strings.Fields(strings.ToLower(query)) {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}

// accesses joins approvals, app sessions and tokens into one entry for each
// person and app, or service and API, the latest sign-in first.
func (s *Service) accesses(tx ReadTx, now time.Time, refreshDisabled bool) ([]Access, error) {
	records, err := activityRecords(tx, now, s.oauthResources)
	if err != nil {
		return nil, err
	}
	entries := map[string]*Access{}
	entry := func(r ActivityRecord) *Access {
		key := "user|" + consentID(r.UserID, r.ClientID)
		if r.SubjectKind == "client" {
			key = "client|" + r.ClientID + "|" + r.Audience
		} else {
			r.Audience = "" // of a token, and not of the access
		}
		if entries[key] == nil {
			entries[key] = &Access{ID: activityID("access", key), ClientID: r.ClientID, ClientName: r.ClientName, UserID: r.UserID, UserName: r.UserName, UserEmail: r.UserEmail, Audience: r.Audience, Refresh: []ActivityRecord{}}
		}
		return entries[key]
	}
	for _, r := range records { // newest first
		switch r.Kind {
		case "consents":
			a := entry(r)
			a.Approval = &r
			a.signedIn(r.CreatedAt)
		case "refresh":
			a := entry(r)
			a.signedIn(r.CreatedAt)
			if r.Status == "active" {
				a.Refresh = append(a.Refresh, r)
			} else if r.EndedAt != nil && (a.EndedRefresh == nil || r.EndedAt.After(*a.EndedRefresh.EndedAt)) {
				a.EndedRefresh = &r
			}
		case "tokens":
			a := entry(r)
			if r.GrantType != "refresh_token" {
				a.signedIn(r.CreatedAt)
			}
			if r.Status == "active" {
				if a.Tokens++; a.Token == nil {
					a.Token = &r
				}
			}
		}
	}
	addAppSessions(tx, now, entry)
	out := make([]Access, 0, len(entries))
	for _, a := range entries {
		slices.SortStableFunc(a.Refresh, func(x, y ActivityRecord) int { return y.AbsoluteExpiry.Compare(*x.AbsoluteExpiry) })
		if len(a.Refresh) > 0 {
			a.EndedRefresh = nil
		}
		a.Active = a.Sessions > 0 || a.Tokens > 0 || len(a.Refresh) > 0 && !refreshDisabled
		out = append(out, *a)
	}
	slices.SortFunc(out, func(x, y Access) int {
		if order := y.lastAt().Compare(x.lastAt()); order != 0 {
			return order
		}
		return strings.Compare(x.ID, y.ID)
	})
	return out, nil
}

// addAppSessions adds the sessions that people have or had with apps. They are
// the only trace of someone who is signed in without a live token.
func addAppSessions(tx ReadTx, now time.Time, entry func(ActivityRecord) *Access) {
	users, clients, sessions := map[string]User{}, map[string]ClientRecord{}, map[string]Session{}
	for _, u := range tx.Users() {
		users[u.ID] = u
	}
	for _, c := range tx.Clients() {
		clients[c.ID] = c
	}
	for _, v := range tx.ListSessions() {
		sessions[v.ID] = v
	}
	enders := sessionEnders(tx)
	for _, app := range tx.ListAppSessions() {
		browser, user := sessions[app.OPSessionID], users[app.UserID]
		a := entry(ActivityRecord{ClientID: app.ClientID, ClientName: clients[app.ClientID].Metadata.text("client_name"), UserID: app.UserID, UserName: user.Name, UserEmail: user.Email})
		session := AccessSession{ID: app.OPSessionID, Device: browser.Device, StartedAt: app.CreatedAt, ExpiresAt: activityTime(browser.ExpiresAt), EndedAt: activityTime(app.EndedAt), Reason: app.EndReason, EndedBy: endedBy(userIn(users), enders[app.ID], app.EndReason, app.UserID, true)}
		if session.EndedAt == nil && !now.Before(browser.ExpiresAt) { // over, but not yet recorded as such
			session.EndedAt, session.Reason = session.ExpiresAt, "expired"
		}
		if session.EndedAt == nil {
			a.Sessions++
		}
		if a.Session == nil || session.after(*a.Session) {
			a.Session = &session
		}
		a.signedIn(&app.CreatedAt)
		a.signedIn(activityTime(app.LastSeenAt))
	}
}

// after puts open sessions before ended ones, and the latest first.
func (s AccessSession) after(other AccessSession) bool {
	switch {
	case s.EndedAt == nil && other.EndedAt == nil:
		return s.StartedAt.After(other.StartedAt)
	case s.EndedAt == nil || other.EndedAt == nil:
		return s.EndedAt == nil
	}
	return s.EndedAt.After(*other.EndedAt)
}

func (a *Access) signedIn(at *time.Time) {
	if at != nil && at.After(a.lastAt()) {
		a.LastAt = at
	}
}
func (a Access) lastAt() time.Time {
	if a.LastAt == nil {
		return time.Time{}
	}
	return *a.LastAt
}

// endAccess ends all of an Access, or with the kind "offline" only its refresh
// tokens and the access tokens they got.
func (s *Service) endAccess(ctx context.Context, tx Tx, admin Principal, kind, id string, now time.Time) error {
	list, err := s.accesses(tx, now, false)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, func(a Access) bool { return a.ID == id })
	if i < 0 {
		return ErrNotFound
	}
	a := list[i]
	actor, client, end := AuditUser(admin.User), auditClientByID(tx, a.ClientID), Ending{now, admin.User.ID, "access_revoked"}
	switch {
	case kind == "offline" && len(a.Refresh) == 0, !a.Active && !a.approved():
		return ErrActivityNotActive
	case kind == "offline":
		s.audit(ctx, tx, actor, AuditTokenRevoke, client, "offline access of "+AuditUserByID(tx, a.UserID).Name)
		for _, r := range a.Refresh {
			tx.RevokeRefreshFamily(r.FamilyID, end)
		}
	case a.Audience != "":
		s.audit(ctx, tx, actor, AuditTokenRevoke, client, "all access tokens for "+a.Audience)
		for _, t := range tx.ListAccessTokens() {
			if t.ClientID == a.ClientID && t.SubjectKind == "client" && t.Audience == a.Audience && activityStatus(t.Revoked, false, t.ExpiresAt, now, "") == "active" {
				tx.RevokeAccessToken(t.Hash, end)
			}
		}
	default:
		action := AuditTokenRevoke
		if a.approved() {
			action = AuditConsentRevoke
		}
		s.audit(ctx, tx, actor, action, client, "all access of "+AuditUserByID(tx, a.UserID).Name)
		return endClientAccess(tx, a.UserID, a.ClientID, end)
	}
	return nil
}

// endClientAccess takes back a person's approval of an app and ends all that
// the app has for them. What was already used keeps its status.
func endClientAccess(tx Tx, userID, clientID string, end Ending) error {
	now := end.At
	for _, a := range tx.ListAppSessions() {
		if a.UserID == userID && a.ClientID == clientID {
			tx.EndAppSession(a.ID, end.By, end.Reason, now)
		}
	}
	switch consent, err := tx.Consent(userID, clientID); {
	case err == nil && !consent.Revoked:
		end.revoke(&consent.Revoked, &consent.Ended)
		tx.SaveConsent(consent)
	case err != nil && !errors.Is(err, ErrNotFound):
		return err
	}
	for _, f := range tx.ListRefreshFamilies() {
		if f.UserID == userID && f.ClientID == clientID && !f.Revoked {
			tx.RevokeRefreshFamily(f.ID, end)
		}
	}
	for _, t := range tx.ListAuthzTransactions() {
		if t.UserID == userID && t.ClientID == clientID && activityStatus(t.Revoked, t.Consumed, t.ExpiresAt, now, "completed") == "active" {
			end.revoke(&t.Revoked, &t.Ended)
			tx.SaveAuthzTransaction(t)
		}
	}
	for _, c := range tx.ListAuthorizationCodes() {
		if c.UserID == userID && c.ClientID == clientID {
			revokeUnusedCode(tx, c, end)
		}
	}
	for _, t := range tx.ListAccessTokens() {
		if t.UserID == userID && t.ClientID == clientID && activityStatus(t.Revoked, false, t.ExpiresAt, now, "") == "active" {
			tx.RevokeAccessToken(t.Hash, end)
		}
	}
	return nil
}

func revokeUnusedCode(tx Tx, c AuthorizationCode, end Ending) {
	if activityStatus(c.Revoked, c.Consumed, c.ExpiresAt, end.At, "consumed") != "active" {
		return
	}
	end.revoke(&c.Revoked, &c.Ended)
	tx.SaveAuthorizationCode(c)
	for _, t := range tx.ListAccessTokens() {
		if t.CodeHash == c.Hash && activityStatus(t.Revoked, false, t.ExpiresAt, end.At, "") == "active" {
			tx.RevokeAccessToken(t.Hash, end)
		}
	}
}

// RevocationPreview says what revoking a record would end, itself included.
type RevocationPreview struct {
	Ends        []ActivityRecord `json:"ends"`
	AppSessions int              `json:"appSessions"`
	// RenewedBy is a refresh token that stays, and that can get the client a
	// new access token in place of the one that ends.
	RenewedBy *ActivityRecord `json:"renewedBy,omitempty"`
}

var errPreviewOnly = errors.New("revocation preview")

// PreviewRevocation revokes the record and rolls the change back, so what it
// reports cannot differ from what RevokeActivity does.
func (s *Service) PreviewRevocation(ctx context.Context, hash, kind, id string) (RevocationPreview, error) {
	var result RevocationPreview
	err := s.store.Write(ctx, func(tx Tx) error {
		result = RevocationPreview{Ends: []ActivityRecord{}} // the store may run this again
		if _, err := s.principal(tx, hash, true); err != nil {
			return err
		}
		now := s.now()
		before, err := activityRecords(tx, now, s.oauthResources)
		if err != nil {
			return err
		}
		sessions := openAppSessions(tx)
		if err := s.revokeActivity(ctx, tx, hash, kind, id); err != nil {
			return err
		}
		after, err := activityRecords(tx, now, s.oauthResources)
		if err != nil {
			return err
		}
		live, families := map[string]bool{}, map[string]ActivityRecord{}
		for _, r := range after {
			live[r.ID] = r.Status == "active"
			if r.Kind == "refresh" && live[r.ID] {
				families[r.FamilyID] = r
			}
		}
		for _, r := range before {
			if r.Status != "active" || live[r.ID] {
				continue
			}
			result.Ends = append(result.Ends, r)
			if refresh, ok := families[r.FamilyID]; ok && r.Kind == "tokens" {
				result.RenewedBy = &refresh
			}
		}
		result.AppSessions = sessions - openAppSessions(tx)
		return errPreviewOnly
	})
	if errors.Is(err, errPreviewOnly) {
		err = nil
	}
	return result, err
}

func openAppSessions(tx ReadTx) int {
	open := 0
	for _, a := range tx.ListAppSessions() {
		if a.EndedAt.IsZero() {
			open++
		}
	}
	return open
}

// ClientUse counts who and what depends on a client now.
type ClientUse struct {
	ClientID   string `json:"clientId"`
	ClientName string `json:"clientName"`
	Tokens     int    `json:"tokens"`
	People     int    `json:"people"`
}

// ClientsInUse lists the clients with live access tokens or approvals, those
// with the most tokens first.
func (s *Service) ClientsInUse(ctx context.Context, hash string) ([]ClientUse, error) {
	result := []ClientUse{}
	err := s.store.Read(ctx, func(tx ReadTx) error {
		if _, err := s.principal(tx, hash, true); err != nil {
			return err
		}
		records, err := activityRecords(tx, s.now(), s.oauthResources)
		if err != nil {
			return err
		}
		uses := map[string]*ClientUse{}
		for _, r := range records {
			if r.Status != "active" || r.Kind != "tokens" && r.Kind != "consents" {
				continue
			}
			use := uses[r.ClientID]
			if use == nil {
				use = &ClientUse{ClientID: r.ClientID, ClientName: r.ClientName}
				uses[r.ClientID] = use
			}
			if r.Kind == "tokens" {
				use.Tokens++
			} else {
				use.People++
			}
		}
		for _, use := range uses {
			result = append(result, *use)
		}
		slices.SortFunc(result, func(a, b ClientUse) int {
			if a.Tokens != b.Tokens {
				return b.Tokens - a.Tokens
			}
			if a.People != b.People {
				return b.People - a.People
			}
			return strings.Compare(a.ClientID, b.ClientID)
		})
		return nil
	})
	return result, err
}

const signInHours = 24

// SignInHistory counts sign-ins for each of the last 24 clock hours, the
// current one last.
type SignInHistory struct {
	From      time.Time `json:"from"`
	Succeeded []int     `json:"succeeded"`
	Failed    []int     `json:"failed"`
}

// SignInHistory reads the audit log, the only lasting record of sign-ins.
func (s *Service) SignInHistory(ctx context.Context, hash string) (SignInHistory, error) {
	var result SignInHistory
	err := s.store.Read(ctx, func(tx ReadTx) error {
		if _, err := s.principal(tx, hash, true); err != nil {
			return err
		}
		result = SignInHistory{From: s.now().UTC().Truncate(time.Hour).Add(-(signInHours - 1) * time.Hour), Succeeded: make([]int, signInHours), Failed: make([]int, signInHours)}
		for outcome, hours := range map[string][]int{AuditSuccess: result.Succeeded, AuditFailure: result.Failed} {
			counts, err := tx.CountAuditByHour(AuditFilter{Action: AuditSignIn, Result: outcome, From: result.From, To: result.From.Add(signInHours * time.Hour)})
			if err != nil {
				return err
			}
			for hour, count := range counts {
				if hour >= 0 && hour < signInHours {
					hours[hour] = count
				}
			}
		}
		return nil
	})
	return result, err
}
