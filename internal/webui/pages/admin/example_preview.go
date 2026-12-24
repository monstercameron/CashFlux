// SPDX-License-Identifier: MIT

//go:build preview

package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/admin"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// exampleSignIn opens nothing. TestNoExampleServerForUsers looks for it in what users get.
const exampleSignIn = "example-not-a-real-credential"

// exampleShown is set before the first page opens and never again.
var exampleShown bool

// example plays a server for whoever looks at the page. It answers by itself and asks nobody: its
// address is one that can never exist.
type example struct {
	now  func() time.Time
	mood func() string
}

// Example returns a server with made-up users. mood says before every answer how it is: "slow",
// "silent", "error", "signedout", "refused", "unsupported", "many" users, "empty", and anything else
// is a server that is all right.
func Example(now func() time.Time, mood func() string) admin.Server {
	exampleShown = true
	return example{now, mood}
}

// exampleNote says on every state of the page that nothing of it is real.
func exampleNote(ctx context.Context) h.Node {
	if !exampleShown {
		return h.Fragment()
	}
	says := func(text string) kit.Text { return kit.Fn(func(*rx.Track) string { return text }) }
	return design.Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneInfo, Title: says("Example data"), Text: says("This server and its users are made up.")})
}

func (example) Connection() admin.Connection {
	return admin.Connection{Address: "https://server.invalid", SignIn: exampleSignIn}
}

func (e example) Get(ctx context.Context, _ admin.Connection, path string) (int, []byte, error) {
	users := 64
	switch e.mood() {
	case "slow":
		select {
		case <-time.After(4 * time.Second):
		case <-ctx.Done():
			return 0, nil, ctx.Err()
		}
	case "silent":
		return 0, nil, errors.New("admin: the example does not answer")
	case "error":
		return 500, nil, nil
	case "signedout":
		return 401, nil, nil
	case "refused":
		return 403, nil, nil
	case "unsupported":
		return 404, nil, nil
	case "many":
		users = 200
	case "empty":
		users = 0
	}
	at, err := url.Parse(path)
	if err != nil {
		return 0, nil, err
	}
	var body any
	switch at.Path {
	case "/v1/admin/overview":
		body = map[string]any{"totalUsers": users}
		if users > 0 {
			body = map[string]any{
				"totalUsers": users, "totalBlobBytes": 3_200_000_000, "todayRequests": 1204, "todayTokens": 12_096_300,
				"subsActive": 31, "subsTrialing": 4, "subsPastDue": 2, "subsCanceled": 5,
			}
		}
	case "/v1/admin/pending-devices":
		waiting := []map[string]any{}
		for i := range 2 {
			if users == 64 {
				waiting = append(waiting, map[string]any{
					"deviceId": fmt.Sprint("device-", i), "label": []string{"Firefox on Windows", ""}[i],
					"requestedAt": e.now().Add(-2 * time.Minute).Format(time.RFC3339), "expiresAt": e.now().Add(8 * time.Minute).Format(time.RFC3339),
				})
			}
		}
		body = waiting
	case "/v1/admin/users":
		body = e.users(users, at.Query())
	default:
		return 404, nil, nil
	}
	out, err := json.Marshal(body)
	return 200, out, err
}

// users answers like the server does: a part of those that match, and whether there are more.
func (e example) users(all int, asked url.Values) map[string]any {
	limit, _ := strconv.Atoi(asked.Get("limit"))
	offset, _ := strconv.Atoi(asked.Get("offset"))
	found := []map[string]any{}
	for i := range all {
		if user := e.user(i); strings.Contains(user["username"].(string), strings.ToLower(asked.Get("q"))) {
			found = append(found, user)
		}
	}
	from := min(max(offset, 0), len(found))
	to := min(from+max(limit, 0), len(found))
	return map[string]any{"users": found[from:to], "hasMore": to < len(found)}
}

// user is one made-up person. The first ones show what a row can say, the others are ordinary.
func (e example) user(i int) map[string]any {
	names := []string{"maya@example.com", "sam", "a.very.long.address.of.somebody@accounting.example.com", "", "lee@example.com"}
	out := map[string]any{
		"id": fmt.Sprintf("example-%04d", i), "username": fmt.Sprint("user", i), "email": "", "provider": "password", "role": "member",
		"devices": 1 + i%3, "workspaces": 1, "lastSyncAt": e.now().Add(-time.Duration(i) * time.Hour).Format(time.RFC3339),
		"suspended": i == 1, "subscriptionStatus": "active", "subscriptionPlan": []string{"personal_annual", "personal_monthly"}[i%2],
		"createdAt": e.now().AddDate(0, 0, -80-i).Format(time.RFC3339),
	}
	if i < len(names) {
		out["username"] = names[i]
	}
	switch i {
	case 0:
		out["role"] = "owner"
	case 2:
		out["role"], out["subscriptionStatus"] = "viewer", "past_due"
	case 3:
		out["lastSyncAt"], out["provider"] = "", "device"
	case 4:
		out["subscriptionStatus"] = "trialing"
	}
	return out
}
