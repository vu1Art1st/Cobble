package blackboard

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func seedGraphChallenge(t *testing.T, b *Blackboard, id, externalID string) {
	t.Helper()
	now := WorkbenchNow()
	if err := b.InsertProject(Project{
		ID: "prj_graph", Name: "Graph project", Status: "active", Environment: "production",
		Source: "local", SourceID: "src-graph", SourceHash: strings.Repeat("a", 64),
		ProjectionVersion: "1", Revision: 1, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		// Reuse the project when two challenges are seeded.
		if _, found, getErr := b.GetProject("prj_graph"); getErr != nil || !found {
			t.Fatal(err)
		}
	}
	if err := b.InsertWorkbenchChallenge(WorkbenchChallenge{
		ID: id, ProjectID: "prj_graph", Environment: "production", Source: "local",
		ExternalID: externalID, Title: "Graph challenge", Description: "reach the goal",
		Status: "unseen", SourceID: "src-" + id, SourceHash: strings.Repeat("b", 64),
		ProjectionVersion: "1", Revision: 1, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestGraphAutoEdgesHintsAssetsAndAnchors(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "graph.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	runtimePID := "platform-chal-1"
	seedGraphChallenge(t, b, "chal_graph", runtimePID)
	if err := b.UpsertChallenge(Challenge{PID: runtimePID, Title: "runtime", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	intentID, err := b.AddChallengeIntent(runtimePID, "explore", "run_tool", `{"tool":"file"}`, "identify the binary")
	if err != nil {
		t.Fatal(err)
	}
	factID, err := b.AddFactReturningID(runtimePID, "ELF64 binary", fmt.Sprintf("intent#%d", intentID), 0.9)
	if err != nil {
		t.Fatal(err)
	}
	hint, err := b.AddHint("chal_graph", "look at the strings output", "operator")
	if err != nil || hint.ID == 0 {
		t.Fatalf("hint=%+v err=%v", hint, err)
	}
	asset, err := b.UpsertAsset("chal_graph", "file", "sha256:abc", "attachment.bin", `{"size":10}`)
	if err != nil {
		t.Fatal(err)
	}
	again, err := b.UpsertAsset("chal_graph", "file", "sha256:abc", "renamed.bin", `{"size":10}`)
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != asset.ID || again.Label != "renamed.bin" || again.IdentityKey != "sha256:abc" {
		t.Fatalf("asset dedup failed: first=%+v again=%+v", asset, again)
	}
	if err := b.AnchorAsset(asset.ID, "fact", fmt.Sprintf("%d", factID)); err != nil {
		t.Fatal(err)
	}
	snapshot, err := b.ExportGraph("chal_graph")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.ChallengeID != "chal_graph" || snapshot.Revision == "" {
		t.Fatalf("unexpected snapshot header: %+v", snapshot)
	}
	kinds := map[string]int{}
	for _, node := range snapshot.Nodes {
		kinds[node.Kind]++
	}
	for _, kind := range []string{"goal", "intent", "fact", "hint"} {
		if kinds[kind] == 0 {
			t.Fatalf("missing node kind %s: %+v", kind, kinds)
		}
	}
	relations := map[string]bool{}
	for _, edge := range snapshot.Edges {
		relations[edge.Rel] = true
	}
	for _, rel := range []string{"spawns", "derived_from", "yields"} {
		if !relations[rel] {
			t.Fatalf("missing edge relation %s: %+v", rel, snapshot.Edges)
		}
	}
	if len(snapshot.Assets) != 1 || len(snapshot.Anchors) != 1 {
		t.Fatalf("assets=%+v anchors=%+v", snapshot.Assets, snapshot.Anchors)
	}
	if snapshot.Anchors[0].NodeKind != "fact" {
		t.Fatalf("unexpected anchor: %+v", snapshot.Anchors[0])
	}
}

func TestGraphEdgeValidationRejectsIllegalEdges(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "graph-errors.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	seedGraphChallenge(t, b, "chal_a", "")
	seedGraphChallenge(t, b, "chal_b", "")
	intentA, err := b.AddChallengeIntent("chal_a", "explore", "run_tool", "{}", "")
	if err != nil {
		t.Fatal(err)
	}
	intentB, err := b.AddChallengeIntent("chal_b", "explore", "run_tool", "{}", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddEdge(GraphEdgeInput{
		ChallengeID: "chal_a", SrcKind: "intent", SrcID: fmt.Sprint(intentA),
		Rel: "spawns", DstKind: "intent", DstID: fmt.Sprint(intentB),
	}); !errors.Is(err, ErrGraphInvalidEdge) {
		t.Fatalf("illegal relation accepted: %v", err)
	}
	if _, err := b.AddEdge(GraphEdgeInput{
		ChallengeID: "chal_a", SrcKind: "goal", SrcID: "chal_b",
		Rel: "spawns", DstKind: "intent", DstID: fmt.Sprint(intentA),
	}); !errors.Is(err, ErrGraphNodeMissing) {
		t.Fatalf("cross-challenge goal accepted: %v", err)
	}
	if _, err := b.AddEdge(GraphEdgeInput{
		ChallengeID: "chal_a", SrcKind: "intent", SrcID: fmt.Sprint(intentA),
		Rel: "depends_on", DstKind: "intent", DstID: fmt.Sprint(intentA),
	}); !errors.Is(err, ErrGraphInvalidEdge) {
		t.Fatalf("self-loop accepted: %v", err)
	}
	if _, err := b.AddHint("chal_missing", "hello", ""); !errors.Is(err, ErrGraphUnknownChallenge) {
		t.Fatalf("hint on unknown challenge accepted: %v", err)
	}
}

func TestGraphHintsResolveRuntimePID(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "graph-hints.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	seedGraphChallenge(t, b, "chal_runtime", "pid-42")
	if _, err := b.AddHint("chal_runtime", "consider the footer", "operator"); err != nil {
		t.Fatal(err)
	}
	hints, err := b.ListHints("pid-42", 10)
	if err != nil || len(hints) != 1 || hints[0].Content != "consider the footer" {
		t.Fatalf("hints=%+v err=%v", hints, err)
	}
}

func TestGraphAutoCreatesArtifactAssetAndAnchor(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "graph-assets.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	pid := "platform-asset-1"
	seedGraphChallenge(t, b, "chal_asset", pid)
	if err := b.UpsertChallenge(Challenge{PID: pid, Title: "runtime", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	intentID, err := b.AddChallengeIntent(pid, "explore", "run_tool", `{"tool":"file"}`, "")
	if err != nil {
		t.Fatal(err)
	}
	artifactID := "intent-1-file-stdout"
	if _, err := b.AddArtifact(Artifact{
		ArtifactID: artifactID, ChallengeID: pid, IntentID: intentID, Kind: "tool_stdout",
		Path: "var/data/out.txt", SHA256: strings.Repeat("c", 64), Bytes: 10,
	}); err != nil {
		t.Fatal(err)
	}
	factID, err := b.AddFactReturningID(pid, "tool output", fmt.Sprintf("intent#%d", intentID), 0.8)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.LinkFactToArtifacts(pid, factID, intentID); err != nil {
		t.Fatal(err)
	}
	snapshot, err := b.GraphSnapshot("chal_asset")
	if err != nil {
		t.Fatal(err)
	}
	assetsByKind := map[string]ChallengeAsset{}
	for _, asset := range snapshot.Assets {
		assetsByKind[asset.Kind] = asset
	}
	if len(snapshot.Assets) != 2 || assetsByKind["artifact"].IdentityKey != strings.Repeat("c", 64) ||
		assetsByKind["file"].IdentityKey != "sha256:"+strings.Repeat("c", 64) {
		t.Fatalf("unexpected assets: %+v", snapshot.Assets)
	}
	if len(snapshot.Anchors) != 2 {
		t.Fatalf("unexpected anchors: %+v", snapshot.Anchors)
	}
	for _, anchor := range snapshot.Anchors {
		if anchor.NodeKind != "fact" || anchor.NodeID != fmt.Sprint(factID) {
			t.Fatalf("unexpected anchor: %+v", anchor)
		}
	}
}

func TestGraphFindingProvesEdgeFollowsSourceFact(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "graph-findings.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	pid := "platform-finding-1"
	seedGraphChallenge(t, b, "chal_finding", pid)
	if err := b.UpsertChallenge(Challenge{PID: pid, Title: "runtime", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	intentID, err := b.AddChallengeIntent(pid, "explore", "run_tool", `{"tool":"file"}`, "")
	if err != nil {
		t.Fatal(err)
	}
	factID, err := b.AddFactReturningID(pid, "found flag literal", fmt.Sprintf("intent#%d", intentID), 0.9)
	if err != nil {
		t.Fatal(err)
	}
	candidateID, err := b.AddFlagCandidate(FlagCandidate{
		ChallengeID: "chal_finding", SourceFactID: factID, Flag: "flag{graph}", Body: "from fact",
	})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := b.GraphSnapshot("chal_finding")
	if err != nil {
		t.Fatal(err)
	}
	foundFinding := false
	for _, node := range snapshot.Nodes {
		if node.Kind == "finding" && node.NodeID == fmt.Sprint(candidateID) {
			foundFinding = true
		}
	}
	if !foundFinding {
		t.Fatalf("finding node missing: %+v", snapshot.Nodes)
	}
	proved := false
	for _, edge := range snapshot.Edges {
		if edge.Rel == "proves" && edge.SrcKind == "intent" && edge.SrcID == fmt.Sprint(intentID) &&
			edge.DstKind == "finding" && edge.DstID == fmt.Sprint(candidateID) {
			proved = true
		}
	}
	if !proved {
		t.Fatalf("proves edge missing: %+v", snapshot.Edges)
	}
}

func TestGraphPaginationIsStableAndCoversFullSnapshot(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "graph-page.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	pid := "pid-graph-page"
	seedGraphChallenge(t, b, "chal_page", pid)
	if err := b.UpsertChallenge(Challenge{PID: pid, Title: "runtime", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 7; i++ {
		intentID, err := b.AddChallengeIntent(pid, "explore", "run_tool", fmt.Sprintf(`{"n":%d}`, i), "")
		if err != nil {
			t.Fatal(err)
		}
		factID, err := b.AddFactReturningID(pid, fmt.Sprintf("fact %d", i), fmt.Sprintf("intent#%d", intentID), 0.5)
		if err != nil {
			t.Fatal(err)
		}
		if err := b.AnchorAsset(mustUpsertAsset(t, b, "chal_page", "endpoint", fmt.Sprintf("https://host/%d", i)), "fact", fmt.Sprint(factID)); err != nil {
			t.Fatal(err)
		}
		if _, err := b.AddHint("chal_page", fmt.Sprintf("hint %d", i), "operator"); err != nil {
			t.Fatal(err)
		}
	}
	full, err := b.GraphSnapshot("chal_page")
	if err != nil {
		t.Fatal(err)
	}
	if full.HasMore || full.NextCursor != "" {
		t.Fatalf("legacy full snapshot should not paginate: %+v", full)
	}

	var nodes []GraphNode
	var edges []GraphEdge
	var assets []ChallengeAsset
	var anchors []AssetAnchor
	cursor := ""
	pages := 0
	for {
		page, err := b.GraphSnapshotPage("chal_page", GraphPageOptions{Limit: 2, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		if page.Revision != full.Revision {
			t.Fatalf("revision changed across pages: %s vs %s", page.Revision, full.Revision)
		}
		nodes = append(nodes, page.Nodes...)
		edges = append(edges, page.Edges...)
		assets = append(assets, page.Assets...)
		anchors = append(anchors, page.Anchors...)
		pages++
		if !page.HasMore {
			if page.NextCursor != "" {
				t.Fatalf("last page has a cursor")
			}
			break
		}
		if page.NextCursor == "" {
			t.Fatal("page reports has_more without next_cursor")
		}
		cursor = page.NextCursor
		if pages > 50 {
			t.Fatal("pagination did not terminate")
		}
	}
	if len(nodes) != len(full.Nodes) || len(edges) != len(full.Edges) ||
		len(assets) != len(full.Assets) || len(anchors) != len(full.Anchors) {
		t.Fatalf("paged totals differ: nodes=%d/%d edges=%d/%d assets=%d/%d anchors=%d/%d",
			len(nodes), len(full.Nodes), len(edges), len(full.Edges), len(assets), len(full.Assets), len(anchors), len(full.Anchors))
	}
	for i := range full.Nodes {
		if nodes[i].Kind != full.Nodes[i].Kind || nodes[i].NodeID != full.Nodes[i].NodeID {
			t.Fatalf("node order differs at %d: %+v vs %+v", i, nodes[i], full.Nodes[i])
		}
	}
	for i := range full.Edges {
		if edges[i].ID != full.Edges[i].ID {
			t.Fatalf("edge order differs at %d", i)
		}
	}

	// Invalid paging inputs are stable errors.
	if _, err := b.GraphSnapshotPage("chal_page", GraphPageOptions{Limit: 501}); !errors.Is(err, ErrGraphInvalidLimit) {
		t.Fatalf("oversized limit accepted: %v", err)
	}
	if _, err := b.GraphSnapshotPage("chal_page", GraphPageOptions{Limit: -1}); !errors.Is(err, ErrGraphInvalidLimit) {
		t.Fatalf("negative limit accepted: %v", err)
	}
	if _, err := b.GraphSnapshotPage("chal_page", GraphPageOptions{Limit: 2, Cursor: "not-base64!"}); !errors.Is(err, ErrGraphInvalidCursor) {
		t.Fatalf("invalid cursor accepted: %v", err)
	}
	first, err := b.GraphSnapshotPage("chal_page", GraphPageOptions{Limit: 1})
	if err != nil || first.NextCursor == "" {
		t.Fatalf("first page: %+v err=%v", first, err)
	}
	if _, err := b.AddHint("chal_page", "new hint after cursor", "operator"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.GraphSnapshotPage("chal_page", GraphPageOptions{Limit: 1, Cursor: first.NextCursor}); !errors.Is(err, ErrGraphCursorStale) {
		t.Fatalf("stale cursor accepted: %v", err)
	}
}

func TestGraphLimitOnePagingBoundary(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "graph-boundary.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	seedGraphChallenge(t, b, "chal_one", "")
	if _, err := b.AddHint("chal_one", "second node", "operator"); err != nil {
		t.Fatal(err)
	}
	page, err := b.GraphSnapshotPage("chal_one", GraphPageOptions{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Nodes) != 1 || !page.HasMore || page.NextCursor == "" {
		t.Fatalf("limit=1 boundary wrong: %+v", page)
	}
	last, err := b.GraphSnapshotPage("chal_one", GraphPageOptions{Limit: 1, Cursor: page.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	if len(last.Nodes) != 1 || last.Nodes[0].Kind != "hint" || last.HasMore || last.NextCursor != "" {
		t.Fatalf("unexpected final page: %+v", last)
	}
}

func mustUpsertAsset(t *testing.T, b *Blackboard, challengeID, kind, identity string) int64 {
	t.Helper()
	asset, err := b.UpsertAsset(challengeID, kind, identity, identity, `{}`)
	if err != nil {
		t.Fatal(err)
	}
	return asset.ID
}
