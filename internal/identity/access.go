package identity

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"
)

// AccessStep is one record in the life of a sign-in. Besides the kinds that
// can be revoked, it can be a "session" or an "id-token".
type AccessStep struct {
	ActivityRecord
	Device string `json:"device,omitempty"`
	// Renewed counts the earlier refresh tokens that this one replaced.
	Renewed int `json:"renewed,omitempty"`
}

// SignInAccess is everything retained from one sign-in, or from one token that
// a client got without a person's sign-in.
type SignInAccess struct {
	ID         string       `json:"id"`
	ClientID   string       `json:"clientId"`
	ClientName string       `json:"clientName"`
	UserID     string       `json:"userId,omitempty"`
	UserName   string       `json:"userName,omitempty"`
	UserEmail  string       `json:"userEmail,omitempty"`
	StartedAt  *time.Time   `json:"startedAt"`
	Steps      []AccessStep `json:"steps"`
}

type SignInAccessList struct {
	SignIns  []SignInAccess `json:"signIns"`
	Total    int            `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"pageSize"`
}

// AccessBySignIn groups the activity records by the sign-in they came from,
// newest sign-in first.
func (s *Service) AccessBySignIn(ctx context.Context, hash, query string, page int) (SignInAccessList, error) {
	result := SignInAccessList{SignIns: []SignInAccess{}, Page: max(page, 1), PageSize: 10}
	err := s.store.Read(ctx, func(tx ReadTx) error {
		if _, err := s.principal(tx, hash, true); err != nil {
			return err
		}
		now := s.now()
		records, err := activityRecords(tx, now, s.oauthResources)
		if err != nil {
			return err
		}
		consents, groups, order := map[string]ActivityRecord{}, map[string][]ActivityRecord{}, []string{}
		for _, r := range records {
			if r.Kind == "consents" {
				consents[consentID(r.UserID, r.ClientID)] = r
				continue
			}
			if groups[r.signIn] == nil {
				order = append(order, r.signIn)
			}
			groups[r.signIn] = append(groups[r.signIn], r)
		}
		sessions := map[string]Session{}
		for _, v := range tx.ListSessions() {
			sessions[v.ID] = v
		}
		query = strings.ToLower(strings.TrimSpace(query))
		all := []SignInAccess{}
		for _, key := range order {
			access := signInAccess(key, groups[key], consents, sessions, now)
			if strings.Contains(strings.ToLower(strings.Join([]string{access.ClientID, access.ClientName, access.UserID, access.UserName, access.UserEmail}, "\n")), query) {
				all = append(all, access)
			}
		}
		sort.SliceStable(all, func(i, j int) bool {
			a, b := all[i].StartedAt, all[j].StartedAt
			return a != nil && (b == nil || a.After(*b))
		})
		result.Total = len(all)
		result.Page = min(result.Page, max(1, (len(all)+9)/10))
		start := (result.Page - 1) * 10
		result.SignIns = all[start:min(start+10, len(all))]
		return nil
	})
	return result, err
}

// signInAccess orders the records of one sign-in, given newest first, from
// consent to tokens. Tokens that a newer one replaced are left out.
func signInAccess(key string, records []ActivityRecord, consents map[string]ActivityRecord, sessions map[string]Session, now time.Time) SignInAccess {
	kinds, session := map[string][]ActivityRecord{}, ""
	access := SignInAccess{ID: activityID("sign-in", key), Steps: []AccessStep{}}
	for _, r := range records {
		kinds[r.Kind] = append(kinds[r.Kind], r)
		access.ClientID, access.ClientName = r.ClientID, r.ClientName
		if r.UserID != "" { // a pending request has nobody yet
			access.UserID, access.UserName, access.UserEmail = r.UserID, r.UserName, r.UserEmail
		}
		if r.session != "" {
			session = r.session
		}
		if r.CreatedAt != nil {
			access.StartedAt = r.CreatedAt // ends at the oldest
		}
	}
	add := func(r ActivityRecord) { access.Steps = append(access.Steps, AccessStep{ActivityRecord: r}) }
	if consent, ok := consents[consentID(access.UserID, access.ClientID)]; ok && session != "" {
		add(consent)
	}
	if v, ok := sessions[session]; ok {
		status := activityStatus(false, !v.EndedAt.IsZero(), v.ExpiresAt, now, "ended")
		add(ActivityRecord{ID: v.ID, Kind: "session", Status: status, CreatedAt: activityTime(v.CreatedAt), ExpiresAt: activityTime(v.ExpiresAt)})
		access.Steps[len(access.Steps)-1].Device = v.Device
	}
	for _, r := range slices.Concat(kinds["transactions"], kinds["codes"]) {
		add(r)
	}
	for _, r := range kinds["tokens"] {
		if r.IDTokenExpiresAt != nil {
			add(ActivityRecord{ID: r.ID + "-id", Kind: "id-token", Status: activityStatus(false, false, *r.IDTokenExpiresAt, now, ""), CreatedAt: r.CreatedAt, ExpiresAt: r.IDTokenExpiresAt})
			break
		}
	}
	for i, r := range kinds["tokens"] {
		if i == 0 || r.Status == "active" {
			add(r)
		}
	}
	if refresh := kinds["refresh"]; len(refresh) > 0 {
		latest := max(0, slices.IndexFunc(refresh, func(r ActivityRecord) bool { return r.Status != "consumed" }))
		add(refresh[latest])
		access.Steps[len(access.Steps)-1].Renewed = len(refresh) - 1
	}
	return access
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
