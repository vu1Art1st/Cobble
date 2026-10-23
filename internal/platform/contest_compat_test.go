package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestContestPacketAliasesAndMarkdownAttachments(t *testing.T) {
	var p Problem
	if err := json.Unmarshal([]byte(`{"pid":"65711f4e2b1c3d4e5f607182","title":"traffic","score":150,"tag":["traffic"],"already_solved":true}`), &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Tags) != 1 || p.Tags[0] != "traffic" || !p.AlreadySolved {
		t.Fatalf("tag alias not parsed: %+v", p)
	}

	raw := []byte(`{
		"err": null,
		"title": "traffic",
		"desc": "download [evidence.zip](http://10.0.0.8/download/evidence.zip)",
		"score": 150,
		"tag": ["traffic"],
		"enable_submit_flag": true,
		"already_solved": true
	}`)
	var d ChallengeDetail
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	if d.Description == "" || len(d.Tags) != 1 || len(d.Attachments) != 1 || !d.AlreadySolved {
		t.Fatalf("contest packet shape not normalized: %+v", d)
	}
	if d.Attachments[0].Name != "evidence.zip" || d.Attachments[0].URL != "http://10.0.0.8/download/evidence.zip" {
		t.Fatalf("bad markdown attachment: %+v", d.Attachments[0])
	}
}

func TestCustomEndpointPaths(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Path)
		switch r.URL.Path {
		case "/v2/auth":
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			if r.PostForm.Get("pass") != testDigest {
				writeJSON(w, 200, `{"err":"wrong password"}`)
				return
			}
			writeJSON(w, 200, fmt.Sprintf(`{"err":null,"uid":%q,"sig":"good"}`, testUID))
		case "/v2/problems":
			if r.URL.Query().Get("problem_type") != "custom" {
				writeJSON(w, 200, `{"err":"bad problem_type"}`)
				return
			}
			if !hasGoodCookie(r) {
				writeJSON(w, 200, `{"err":"login_required"}`)
				return
			}
			writeJSON(w, 200, `{"err":null,"problems":[{"pid":"65711f4e2b1c3d4e5f607182","title":"p","score":1,"tag":["misc"]}]}`)
		case "/v2/problems/detail":
			if !hasGoodCookie(r) {
				writeJSON(w, 200, `{"err":"login_required"}`)
				return
			}
			writeJSON(w, 200, `{"err":null,"title":"p","desc":"see [a.bin](http://download.invalid/a.bin)","tag":["misc"]}`)
		case "/v2/problems/answer":
			if !hasGoodCookie(r) {
				writeJSON(w, 200, `{"err":"login_required"}`)
				return
			}
			writeJSON(w, 200, `{"err":null,"score":1,"msg":"ok"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c, err := New(Config{
		BaseURL:              srv.URL,
		UID:                  testUID,
		Password:             testPassword,
		ProblemType:          "custom",
		AllowPrivateNetworks: true,
		Endpoints: Endpoints{
			Login:  "/v2/auth",
			List:   "/v2/problems",
			Query:  "/v2/problems/detail",
			Submit: "/v2/problems/answer",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	problems, err := c.ListChallenges(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 1 || len(problems[0].Tags) != 1 {
		t.Fatalf("problems: %+v", problems)
	}
	if _, err := c.ChallengeDetail(context.Background(), problems[0].PID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SubmitFlag(context.Background(), problems[0].PID, "flag{x}"); err != nil {
		t.Fatal(err)
	}
	// The first list request intentionally gets login_required, then the
	// client logs in and retries the list before querying and submitting.
	want := []string{"/v2/problems", "/v2/auth", "/v2/problems", "/v2/problems/detail", "/v2/problems/answer"}
	if fmt.Sprint(seen) != fmt.Sprint(want) {
		t.Fatalf("paths: got %v want %v", seen, want)
	}
}
