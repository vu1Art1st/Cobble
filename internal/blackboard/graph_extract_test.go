package blackboard

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestGraphExtractFactAssetsDeduplicatesAndMergesPayload(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "extract.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	pid := "platform-extract-1"
	seedGraphChallenge(t, b, "chal_extract", pid)
	if err := b.UpsertChallenge(Challenge{PID: pid, Title: "runtime", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	content := "tool nmap status=ok service=Example.COM:443/https endpoint=https://Example.COM:443/scan?b=2&a=1 " +
		"credential(kind=api_key,account=svc@example.com,ref=vault:secret/1,mask=sk-****abcd,secret=SUPERSECRET)"
	factID, err := b.AddFactReturningID(pid, content, "intent#1", 0.8)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.ExtractFactGraphAssets(pid, factID, content); err != nil {
		t.Fatal(err)
	}
	if err := b.ExtractFactGraphAssets(pid, factID, content); err != nil {
		t.Fatal(err)
	}
	snapshot, err := b.GraphSnapshot("chal_extract")
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]ChallengeAsset{}
	for _, asset := range snapshot.Assets {
		if _, exists := kinds[asset.Kind]; exists {
			t.Fatalf("duplicate asset kind %s: %+v", asset.Kind, snapshot.Assets)
		}
		kinds[asset.Kind] = asset
	}
	endpoint, ok := kinds["endpoint"]
	if !ok || endpoint.IdentityKey != "https://example.com/scan" {
		t.Fatalf("endpoint identity not normalized: %+v", snapshot.Assets)
	}
	service, ok := kinds["service"]
	if !ok || service.IdentityKey != "example.com:443/https" {
		t.Fatalf("service identity wrong: %+v", snapshot.Assets)
	}
	credential, ok := kinds["credential"]
	if !ok || credential.IdentityKey != "credential:api_key/svc@example.com" {
		t.Fatalf("credential identity wrong: %+v", snapshot.Assets)
	}
	for _, asset := range snapshot.Assets {
		if strings.Contains(asset.PayloadJSON, "SUPERSECRET") || strings.Contains(asset.Label, "SUPERSECRET") {
			t.Fatalf("credential secret leaked into asset: %+v", asset)
		}
	}
	if len(snapshot.Anchors) != 3 {
		t.Fatalf("expected one anchor per extracted asset, got %+v", snapshot.Anchors)
	}
	for _, anchor := range snapshot.Anchors {
		if anchor.NodeKind != "fact" || anchor.NodeID != strconv.FormatInt(factID, 10) {
			t.Fatalf("unexpected anchor: %+v", anchor)
		}
	}

	// Upsert merges payload arrays and keeps identity stable.
	first, err := b.UpsertAsset("chal_extract", "endpoint", endpoint.IdentityKey, "first", `{"tags":["a"],"meta":{"x":1}}`)
	if err != nil {
		t.Fatal(err)
	}
	merged, err := b.UpsertAsset("chal_extract", "endpoint", endpoint.IdentityKey, "second", `{"tags":["b"],"meta":{"y":2}}`)
	if err != nil {
		t.Fatal(err)
	}
	if merged.ID != first.ID || merged.Label != "second" {
		t.Fatalf("identity/label merge failed: %+v vs %+v", first, merged)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(merged.PayloadJSON), &payload); err != nil {
		t.Fatal(err)
	}
	tags, _ := payload["tags"].([]any)
	if len(tags) != 2 || tags[0] != "a" || tags[1] != "b" {
		t.Fatalf("tags were not unioned: %s", merged.PayloadJSON)
	}
	meta, _ := payload["meta"].(map[string]any)
	if meta["x"] != float64(1) || meta["y"] != float64(2) {
		t.Fatalf("nested payload was not merged: %s", merged.PayloadJSON)
	}
}

func TestGraphExtractIsolatesChallengesAndArtifacts(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "extract-isolation.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	seedGraphChallenge(t, b, "chal_one", "pid-one")
	seedGraphChallenge(t, b, "chal_two", "pid-two")
	for _, item := range []struct{ pid, chal string }{{"pid-one", "chal_one"}, {"pid-two", "chal_two"}} {
		if err := b.UpsertChallenge(Challenge{PID: item.pid, Title: "runtime", Status: "active"}); err != nil {
			t.Fatal(err)
		}
		hash := strings.Repeat("d", 64)
		artifactID := "artifact-" + item.chal
		if _, err := b.AddArtifact(Artifact{
			ArtifactID: artifactID, ChallengeID: item.pid, IntentID: 1, Kind: "tool_stdout",
			Path: "out.bin", SHA256: hash, Bytes: 4,
			Metadata: `{"binary":true,"binary_format":"elf","endpoints":["https://shared.example/x"]}`,
		}); err != nil {
			t.Fatal(err)
		}
		factID, err := b.AddFactReturningID(item.pid, "tool output", "intent#1", 0.8)
		if err != nil {
			t.Fatal(err)
		}
		if err := b.ExtractArtifactGraphAssets(item.pid, artifactID, factID); err != nil {
			t.Fatal(err)
		}
	}
	for _, chal := range []string{"chal_one", "chal_two"} {
		snapshot, err := b.GraphSnapshot(chal)
		if err != nil {
			t.Fatal(err)
		}
		kinds := map[string]int{}
		for _, asset := range snapshot.Assets {
			kinds[asset.Kind]++
			if asset.ChallengeID != chal {
				t.Fatalf("asset crossed challenge scope: %+v", asset)
			}
		}
		if kinds["file"] != 1 || kinds["binary"] != 1 || kinds["endpoint"] != 1 {
			t.Fatalf("challenge %s missing extracted assets: %+v", chal, snapshot.Assets)
		}
	}
}

func TestGraphAnchorRejectsMissingNodeWithoutPartialWrite(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "anchor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	seedGraphChallenge(t, b, "chal_anchor", "")
	asset, err := b.UpsertAsset("chal_anchor", "file", "sha256:"+strings.Repeat("e", 64), "f", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.AnchorAsset(asset.ID, "fact", "9999"); !errors.Is(err, ErrGraphNodeMissing) {
		t.Fatalf("missing node anchor accepted: %v", err)
	}
	snapshot, err := b.GraphSnapshot("chal_anchor")
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Anchors) != 0 {
		t.Fatalf("failed anchor left a partial row: %+v", snapshot.Anchors)
	}
}

func TestGraphExtractParsersAreConservativeOnBadInput(t *testing.T) {
	inputs := []string{"", "https://", "https://exa mple.com/x", "service=host:99999/tcp",
		"service=host/tcp", "credential()", "credential(kind=token,account=)", "credential(kind=token,account=user,secret=abc",
		"truncated https://example.com/a?b=", "ttps://example.com/x"}
	for _, input := range inputs {
		items := extractAssetsFromText(input)
		for _, item := range items {
			if strings.Contains(item.identityKey, "truncated") || strings.Contains(item.identityKey, "abc") {
				t.Fatalf("parser invented an asset from %q: %+v", input, items)
			}
		}
	}
	if items := extractAssetsFromMetadata("{not json"); len(items) != 0 {
		t.Fatalf("invalid metadata produced assets: %+v", items)
	}
	if items := extractAssetsFromMetadata(`{"endpoints":["ftp://x"],"services":[{"host":"h","port":0,"proto":"tcp"}],"credentials":[{"kind":"k"}]}`); len(items) != 0 {
		t.Fatalf("invalid metadata entries produced assets: %+v", items)
	}
}
