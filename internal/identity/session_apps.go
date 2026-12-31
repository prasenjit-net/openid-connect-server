package identity

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// SessionApp is one app that a person signed in to within a browser session.
type SessionApp struct {
	ID         string        `json:"id"`
	ClientID   string        `json:"clientId"`
	ClientName string        `json:"clientName"`
	Status     string        `json:"status"`
	CreatedAt  time.Time     `json:"createdAt"`
	EndedAt    *time.Time    `json:"endedAt,omitempty"`
	Reason     string        `json:"reason,omitempty"`
	EndedBy    *SessionEnder `json:"endedBy,omitempty"`
	// Notices say how telling the app about the sign-out went, one for each
	// way to tell it.
	Notices []LogoutNotice `json:"notices"`
	// OfflineUntil is when the refresh tokens that the app got in this session
	// end at the latest. They outlive the session.
	OfflineUntil *time.Time `json:"offlineUntil,omitempty"`
	// AccessID is what AccessList calls the app's access, for administrators.
	AccessID string `json:"accessId,omitempty"`
}

// LogoutNotice is a LogoutDelivery without what must stay on the server. Only
// administrators see why it failed.
type LogoutNotice struct {
	ID          string          `json:"id"`
	Channel     string          `json:"channel"`
	Status      string          `json:"status"`
	At          time.Time       `json:"at"`
	Attempts    int             `json:"attempts,omitempty"`
	ErrorCode   string          `json:"errorCode,omitempty"`
	HTTPStatus  int             `json:"httpStatus,omitempty"`
	NextAttempt *time.Time      `json:"nextAttempt,omitempty"`
	History     []LogoutAttempt `json:"history,omitempty"`
	CanRetry    bool            `json:"canRetry,omitempty"`
}

const logoutRetryWindow = 24 * time.Hour

// retryable reports whether the server can try to tell the app again.
func (d LogoutDelivery) retryable(now time.Time) bool {
	return d.Channel == "backchannel" && d.Status == "failed" && now.Sub(d.CreatedAt) <= logoutRetryWindow
}

// told reports whether telling the app has a status, such as "failed", or
// "pending" until there is a result.
func (a SessionApp) told(status string) bool {
	return slices.ContainsFunc(a.Notices, func(n LogoutNotice) bool {
		return n.Status == status || status == "pending" && n.Status == "delivering"
	})
}

// sessionApps lists the apps of each browser session, by the session's ID. Only
// administrators see more than the apps of userID.
func sessionApps(tx ReadTx, now time.Time, userID string, admin, refreshDisabled bool) (map[string][]SessionApp, error) {
	notices := map[string][]LogoutNotice{}
	for _, d := range tx.ListLogoutDeliveries() {
		if d.AppSessionID == "" || !admin && d.UserID != userID {
			continue
		}
		n := LogoutNotice{ID: d.ID, Channel: d.Channel, Status: d.Status, At: d.UpdatedAt, Attempts: d.Attempts}
		if admin {
			n.ErrorCode, n.HTTPStatus, n.History, n.CanRetry = d.ErrorCode, d.HTTPStatus, d.History, d.retryable(now)
			if d.Status == "pending" {
				n.NextAttempt = activityTime(d.NextAttempt)
			}
		}
		notices[d.AppSessionID] = append(notices[d.AppSessionID], n)
	}
	offline := map[string]time.Time{}
	if !refreshDisabled {
		for _, f := range tx.ListRefreshFamilies() {
			if !admin && f.UserID != userID {
				continue
			}
			active, err := RefreshFamilyActive(tx, f, now)
			if err != nil {
				return nil, err
			}
			if active && f.AbsoluteExpiry.After(offline[f.AppSessionID]) {
				offline[f.AppSessionID] = f.AbsoluteExpiry
			}
		}
	}
	clients, expiries, enders := map[string]ClientRecord{}, map[string]time.Time{}, sessionEnders(tx)
	for _, c := range tx.Clients() {
		clients[c.ID] = c
	}
	for _, v := range tx.ListSessions() {
		expiries[v.ID] = v.ExpiresAt
	}
	apps := map[string][]SessionApp{}
	for _, a := range tx.ListAppSessions() {
		if !admin && a.UserID != userID {
			continue
		}
		app := SessionApp{ID: a.ID, ClientID: a.ClientID, ClientName: clients[a.ClientID].Metadata.text("client_name"), Status: "active", CreatedAt: a.CreatedAt, EndedAt: activityTime(a.EndedAt), Reason: a.EndReason, EndedBy: endedBy(tx.User, enders[a.ID], a.EndReason, a.UserID, admin), Notices: notices[a.ID], OfflineUntil: activityTime(offline[a.ID])}
		switch {
		case app.EndedAt != nil:
			app.Status = "ended"
		case !now.Before(expiries[a.OPSessionID]):
			app.Status = "expired"
		}
		if app.Notices == nil {
			app.Notices = []LogoutNotice{}
		}
		slices.SortFunc(app.Notices, func(x, y LogoutNotice) int { return strings.Compare(x.Channel, y.Channel) })
		if admin {
			app.AccessID = activityID("access", "user|"+consentID(a.UserID, a.ClientID))
		}
		apps[a.OPSessionID] = append(apps[a.OPSessionID], app)
	}
	for _, list := range apps {
		slices.SortFunc(list, func(x, y SessionApp) int {
			return cmp.Or(strings.Compare(strings.ToLower(x.ClientName), strings.ToLower(y.ClientName)), y.CreatedAt.Compare(x.CreatedAt), strings.Compare(x.ID, y.ID))
		})
	}
	return apps, nil
}
