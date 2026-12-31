package oidc

import (
	"cmp"
	"slices"
	"strings"

	"github.com/prasenjit-net/openid-connect-server/internal/identity"
)

func clientName(tx identity.ReadTx, id string) string {
	if client, err := tx.Client(id); err == nil {
		return client.DisplayName()
	}
	return "An app that was removed"
}

func sortedApps(apps map[string]pageApp) []pageApp {
	out := make([]pageApp, 0, len(apps))
	for _, app := range apps {
		out = append(out, app)
	}
	slices.SortFunc(out, func(a, b pageApp) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.State, b.State))
	})
	return out
}

// connectedApps lists the apps a session is signed in to, and what this server
// can do about each when the session ends.
func connectedApps(tx identity.ReadTx, sessionID string) []pageApp {
	apps := map[string]pageApp{}
	if sessionID == "" {
		return nil
	}
	for _, a := range tx.ListAppSessions() {
		if a.OPSessionID != sessionID || !a.EndedAt.IsZero() {
			continue
		}
		app := pageApp{Name: clientName(tx, a.ClientID), State: "Has no way to be told. You may stay signed in there.", Tone: "warn"}
		if client, err := tx.Client(a.ClientID); err == nil {
			if metadataString(client, "backchannel_logout_uri") != "" {
				app.State, app.Tone = "This server tells it directly.", ""
			} else if metadataString(client, "frontchannel_logout_uri") != "" {
				app.State, app.Tone = "Asked through this browser.", ""
			}
		}
		apps[a.ClientID] = app
	}
	return sortedApps(apps)
}

// appOutcomes lists how telling each app went. An app can be told in two ways;
// the most certain result counts.
func appOutcomes(tx identity.ReadTx, sessionID, appSessionID string) []pageApp {
	apps, certainty := map[string]pageApp{}, map[string]int{}
	if sessionID == "" {
		return nil
	}
	for _, d := range tx.ListLogoutDeliveries() {
		if d.OPSessionID != sessionID || d.ClientID == "" || (appSessionID != "" && d.AppSessionID != appSessionID) {
			continue
		}
		app, rank := pageApp{Name: clientName(tx, d.ClientID)}, 0
		switch d.Status {
		case "acknowledged":
			app.State, app.Tone, rank = "Confirmed that you are signed out.", "ok", 5
		case "unconfirmed", "browser_unavailable":
			app.State, rank = "Asked through this browser. It cannot confirm.", 3
		case "failed":
			app.State, app.Tone, rank = "Could not be told. Sign out there yourself.", "err", 2
		case "unsupported":
			app.State, app.Tone, rank = "Has no way to be told. Sign out there yourself.", "warn", 1
		default: // pending or being delivered
			app.State, rank = "Not confirmed yet. This server keeps trying.", 4
		}
		if rank > certainty[d.ClientID] {
			apps[d.ClientID], certainty[d.ClientID] = app, rank
		}
	}
	return sortedApps(apps)
}
