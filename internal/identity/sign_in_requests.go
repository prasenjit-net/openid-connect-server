package identity

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
)

// SignInRequest is one time that an app sent someone here to sign in, and what
// became of it. It joins the request with the code that answered it.
type SignInRequest struct {
	// ID is that of the request's activity record. A silent sign-in has only a
	// code, and uses the ID of that.
	ID string `json:"id"`
	// Status is one of those in signInFilters.
	Status     string `json:"status"`
	ClientID   string `json:"clientId"`
	ClientName string `json:"clientName"`
	// Nobody knows the user until they have signed in. LoginHint is whom the
	// app expects.
	UserID    string    `json:"userId,omitempty"`
	UserName  string    `json:"userName,omitempty"`
	UserEmail string    `json:"userEmail,omitempty"`
	LoginHint string    `json:"loginHint,omitempty"`
	StartedAt time.Time `json:"startedAt"`
	// ApprovedAt is when the app was sent a code that it can exchange for tokens.
	ApprovedAt *time.Time `json:"approvedAt,omitempty"`
	// WaitsUntil is when it gives up on what it is waiting for.
	WaitsUntil *time.Time `json:"waitsUntil,omitempty"`
	// Scopes are what the app asked for, and Declined those that it was not given.
	Scopes   []string `json:"scopes"`
	Declined []string `json:"declined,omitempty"`
	// Prompt and MaxAge are what the app demanded, such as "login" for signing
	// in again. A silent sign-in has "none".
	Prompt      []string `json:"prompt,omitempty"`
	MaxAge      *int64   `json:"maxAge,omitempty"`
	RedirectURI string   `json:"redirectUri"`
	// CodeID is the activity record of the code, SessionID the browser session
	// in which the person answered, and AccessID what AccessList calls the
	// access that the app got.
	CodeID    string `json:"codeId,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
	AccessID  string `json:"accessId,omitempty"`
	// EndedBy and Reason say how a cancelled request ended, as in ActivityRecord.
	EndedBy *SessionEnder `json:"endedBy,omitempty"`
	Reason  string        `json:"reason,omitempty"`
}

// signInFilters groups what a request can wait for and how it can end.
var signInFilters = map[string][]string{
	"waiting":    {"signing_in", "approving", "collecting"},
	"signed_in":  {"signed_in"},
	"refused":    {"refused"},
	"unfinished": {"uncollected", "cancelled", "expired"},
}

// SignInRequestOptions narrows SignInRequests. Status is a group of
// signInFilters, or empty for all. KeptFor is how long the server keeps a
// request.
type SignInRequestOptions struct {
	Query, Status string
	KeptFor       time.Duration
	Page          int
}
type SignInRequestPage struct {
	Requests []SignInRequest `json:"requests"`
	Total    int             `json:"total"`
	Page     int             `json:"page"`
	PageSize int             `json:"pageSize"`
}

// SignInRequests lists the latest sign-in requests, the newest first.
func (s *Service) SignInRequests(ctx context.Context, hash string, opts SignInRequestOptions) (SignInRequestPage, error) {
	result := SignInRequestPage{Requests: []SignInRequest{}, Page: max(opts.Page, 1), PageSize: 10}
	err := s.store.Read(ctx, func(tx ReadTx) error {
		if _, err := s.principal(tx, hash, true); err != nil {
			return err
		}
		statuses, ok := signInFilters[opts.Status]
		if !ok && opts.Status != "" {
			return ValidationError("Invalid sign-in request status.")
		}
		all := slices.DeleteFunc(signInRequests(tx, s.now(), opts.KeptFor), func(r SignInRequest) bool {
			return ok && !slices.Contains(statuses, r.Status) ||
				!matchesWords(opts.Query, r.ID, r.ClientID, r.ClientName, r.UserID, r.UserName, r.UserEmail, r.LoginHint, r.SessionID)
		})
		result.Total = len(all)
		result.Page = min(result.Page, max(1, (len(all)+9)/10))
		start := (result.Page - 1) * 10
		result.Requests = all[start:min(start+10, len(all))]
		return nil
	})
	return result, err
}

func signInRequests(tx ReadTx, now time.Time, keptFor time.Duration) []SignInRequest {
	users, clients := map[string]User{}, map[string]ClientRecord{}
	for _, u := range tx.Users() {
		users[u.ID] = u
	}
	for _, c := range tx.Clients() {
		clients[c.ID] = c
	}
	out := []SignInRequest{}
	add := func(t AuthzTransaction, code *AuthorizationCode) {
		user := users[t.UserID]
		r := SignInRequest{
			ID: activityID("transactions", t.ID), Status: signInStatus(t, code, now),
			ClientID: t.ClientID, ClientName: clients[t.ClientID].Metadata.text("client_name"),
			UserID: t.UserID, UserName: user.Name, UserEmail: user.Email, LoginHint: t.LoginHint,
			StartedAt: t.CreatedAt, Scopes: append([]string{}, t.Scopes...),
			Prompt: t.Prompt, MaxAge: t.MaxAge, RedirectURI: t.RedirectURI, SessionID: t.OPSessionID,
		}
		waitsUntil, end := t.ExpiresAt, t.Ended
		if code != nil {
			end = code.Ended
			r.CodeID, r.ApprovedAt, waitsUntil = activityID("codes", code.Hash), activityTime(code.CreatedAt), code.ExpiresAt
			r.Declined = slices.DeleteFunc(slices.Clone(t.Scopes), func(scope string) bool { return slices.Contains(code.Scopes, scope) })
		}
		if t.ID == "" {
			r.ID = r.CodeID
		}
		if slices.Contains(signInFilters["waiting"], r.Status) {
			r.WaitsUntil = activityTime(waitsUntil)
		}
		if r.Status == "cancelled" {
			r.EndedBy, r.Reason = endedBy(userIn(users), end.By, end.Reason, t.UserID, true), end.Reason
		}
		if r.Status == "signed_in" {
			r.AccessID = activityID("access", "user|"+consentID(t.UserID, t.ClientID))
		}
		out = append(out, r)
	}
	codes := map[string]*AuthorizationCode{}
	for _, c := range tx.ListAuthorizationCodes() {
		switch {
		case c.TransactionID != "":
			codes[c.TransactionID] = &c
		case now.Before(c.CreatedAt.Add(keptFor)): // a used code can stay for much longer
			add(AuthzTransaction{ClientID: c.ClientID, UserID: c.UserID, OPSessionID: c.OPSessionID, RedirectURI: c.RedirectURI, Scopes: c.Scopes, Prompt: []string{"none"}, CreatedAt: c.CreatedAt}, &c)
		}
	}
	for _, t := range tx.ListAuthzTransactions() {
		add(t, codes[t.ID])
	}
	slices.SortFunc(out, func(a, b SignInRequest) int {
		if order := b.StartedAt.Compare(a.StartedAt); order != 0 {
			return order
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// signInStatus says what a request waits for or how it ended, as far as it got.
// The time limit comes before revocation, because signing out later also
// revokes what nobody finished.
func signInStatus(t AuthzTransaction, code *AuthorizationCode, now time.Time) string {
	switch {
	case code != nil:
		return codeStatus(*code, now)
	case t.Consumed && t.ConsentGranted:
		return "uncollected" // an earlier version removed the unused code
	case t.Consumed:
		return "refused"
	case !cmp.Or(t.Ended.At, now).Before(t.ExpiresAt):
		return "expired"
	case t.Revoked:
		return "cancelled"
	case t.UserID == "":
		return "signing_in"
	}
	return "approving"
}

func codeStatus(c AuthorizationCode, now time.Time) string {
	switch {
	case c.Consumed:
		return "signed_in"
	case !cmp.Or(c.Ended.At, now).Before(c.ExpiresAt):
		return "uncollected"
	case c.Revoked:
		return "cancelled"
	}
	return "collecting"
}
