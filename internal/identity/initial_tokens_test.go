package identity

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestInitialTokenClientsFileStore(t *testing.T) {
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	checkInitialTokenClients(t, store)
}

// checkInitialTokenClients lets two people issue tokens, registers clients with
// them, and reads back who issued each token and which clients came from it.
func checkInitialTokenClients(t *testing.T, store Store) {
	t.Helper()
	ctx := context.Background()
	service, err := NewService(store, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	service.now = func() time.Time { now = now.Add(time.Second); return now }
	if err := store.Write(ctx, func(tx Tx) error {
		for _, id := range []string{"invite-ines", "invite-omar"} {
			if err := tx.SaveUser(User{Profile: Profile{ID: id, Name: "Name of " + id, Email: id + "@example.test", Active: true, Role: RoleAdmin}}); err != nil {
				return err
			}
			tx.SaveSession(Session{ID: id + "-session", Hash: id + "-hash", UserID: id, CreatedAt: now, ExpiresAt: now.Add(time.Hour), AuthTime: now})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	const ines, omar = "invite-ines-hash", "invite-omar-hash"
	issue := func(session, label string, uses int) (InitialTokenView, string) {
		t.Helper()
		view, token, err := service.IssueInitialToken(ctx, session, InitialTokenInput{Label: label, MaxUses: uses})
		if err != nil {
			t.Fatal(err)
		}
		return view, token
	}
	register := func(token, name string) ClientView {
		t.Helper()
		client, err := service.RegisterClient(ctx, token, metadata(t, fmt.Sprintf(`{"client_name":%q,"redirect_uris":["https://rp.example/cb"]}`, name)), false)
		if err != nil {
			t.Fatal(err)
		}
		return client
	}
	partner, partnerToken := issue(ines, "Invited partner", 4)
	first := register(partnerToken, "Invited Atlas")
	unused, _ := issue(omar, "Invited later", 1)
	register(partnerToken, "Invited Birch")
	gone := register(partnerToken, "Invited Cedar")
	if err := service.DeleteClient(ctx, ines, gone["client_id"].(string)); err != nil {
		t.Fatal(err)
	}

	// list describes each token as "label by name, status, used/allowed: clients".
	list := func(query string) string {
		t.Helper()
		result, err := service.ListInitialTokens(ctx, omar, query, 1)
		if err != nil {
			t.Fatal(err)
		}
		lines := []string{}
		for _, v := range result.Tokens {
			names := []string{}
			for _, c := range v.Clients {
				names = append(names, c.Name)
			}
			lines = append(lines, fmt.Sprintf("%s by %s, %s, %d/%d: %s", v.Label, v.IssuedByName, v.Status, v.Uses, v.MaxUses, strings.Join(names, " ")))
		}
		return strings.Join(lines, "\n")
	}
	const (
		later = "Invited later by Name of invite-omar, active, 0/1: "
		from  = "Invited partner by Name of invite-ines, active, 3/4: Invited Birch Invited Atlas"
	)
	for _, c := range []struct{ name, query, want string }{
		{"the newest first", "invited", later + "\n" + from},
		{"by a client", "atlas INVITED", from},
		{"by the ID of a client", first["client_id"].(string), from},
		{"by who issued it", "invite-omar", later},
		{"by its ID and status", "active " + partner.ID, from},
		{"a deleted client", "invited cedar", ""},
	} {
		if got := list(c.query); got != c.want {
			t.Fatalf("%s:\n%s\nwant:\n%s", c.name, got, c.want)
		}
	}

	// The client names its token to administrators, and to nobody else.
	id := first["client_id"].(string)
	client, err := service.GetClient(ctx, omar, id)
	if err != nil {
		t.Fatal(err)
	}
	if client["registration_initial_token_label"] != "Invited partner" || client["registration_initial_token_id"] != partner.ID {
		t.Fatalf("the client does not name its token: %v", client)
	}
	own, err := service.ReadRegistration(ctx, first["registration_access_token"].(string), id)
	if err != nil {
		t.Fatal(err)
	}
	for _, view := range []ClientView{first, own} {
		if view["registration_initial_token_label"] != nil || view["registration_initial_token_id"] != nil {
			t.Fatalf("the app was told about its token: %v", view)
		}
	}

	// A token outlives who issued it.
	if err := service.DeleteUser(ctx, ines, "invite-omar"); err != nil {
		t.Fatal(err)
	}
	result, err := service.ListInitialTokens(ctx, ines, unused.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Tokens) != 1 || result.Tokens[0].IssuedByName != "" || result.Tokens[0].IssuedBy != "invite-omar" || result.Tokens[0].Clients == nil {
		t.Fatalf("the token of someone who is gone: %+v", result.Tokens)
	}
}
