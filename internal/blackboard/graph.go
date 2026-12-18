package blackboard

import (
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Graph policy errors. They map onto stable CLI/BFF error codes.
var (
	ErrGraphUnknownChallenge = errors.New("blackboard: unknown workbench challenge")
	ErrGraphInvalidEdge      = errors.New("blackboard: invalid graph edge")
	ErrGraphNodeMissing      = errors.New("blackboard: graph node does not exist")
	ErrGraphInvalidAsset     = errors.New("blackboard: invalid challenge asset")
	ErrGraphInvalidCursor    = errors.New("blackboard: invalid graph cursor")
	ErrGraphCursorStale      = errors.New("blackboard: graph cursor is stale")
	ErrGraphInvalidLimit     = errors.New("blackboard: invalid graph page limit")
)

const (
	maxGraphPageLimit  = 500
	graphCursorVersion = 1
)

var graphNodeKinds = map[string]bool{
	"goal": true, "intent": true, "fact": true, "hint": true, "finding": true,
}

var graphRelations = map[string]bool{
	"spawns": true, "derived_from": true, "yields": true, "proves": true,
	"supports": true, "contradicts": true, "depends_on": true,
}

var graphAssetKinds = map[string]bool{
	"attachment": true, "file": true, "binary": true, "endpoint": true,
	"service": true, "credential": true, "artifact": true,
}

// Hint is one operator-supplied hint for a challenge.
type Hint struct {
	ID          int64  `json:"id"`
	ChallengeID string `json:"challenge_id"`
	Content     string `json:"content"`
	Author      string `json:"author"`
	CreatedAt   int64  `json:"created_at"`
}

// GraphEdge is one validated lineage edge. From is always upstream.
type GraphEdge struct {
	ID          int64  `json:"id"`
	ChallengeID string `json:"challenge_id"`
	SrcKind     string `json:"src_kind"`
	SrcID       string `json:"src_id"`
	Rel         string `json:"rel"`
	DstKind     string `json:"dst_kind"`
	DstID       string `json:"dst_id"`
	CreatedAt   int64  `json:"created_at"`
}

// GraphEdgeInput is the caller-provided edge before validation.
type GraphEdgeInput struct {
	ChallengeID string
	SrcKind     string
	SrcID       string
	Rel         string
	DstKind     string
	DstID       string
}

// GraphNode is one node projected from existing entities. It is never stored.
type GraphNode struct {
	Kind        string  `json:"kind"`
	NodeID      string  `json:"node_id"`
	ChallengeID string  `json:"challenge_id"`
	Environment string  `json:"environment"`
	Title       string  `json:"title"`
	Content     string  `json:"content"`
	State       string  `json:"state"`
	Source      string  `json:"source"`
	Confidence  float64 `json:"confidence"`
	CreatedAt   int64   `json:"created_at"`
	UpdatedAt   int64   `json:"updated_at"`
}

// ChallengeAsset is one challenge-scoped resource node.
type ChallengeAsset struct {
	ID          int64  `json:"id"`
	ChallengeID string `json:"challenge_id"`
	Kind        string `json:"kind"`
	IdentityKey string `json:"identity_key"`
	Label       string `json:"label"`
	PayloadJSON string `json:"payload_json"`
	FirstSeen   int64  `json:"first_seen"`
	LastSeen    int64  `json:"last_seen"`
}

// AssetAnchor attaches one graph node to one challenge asset.
type AssetAnchor struct {
	AssetID   int64  `json:"asset_id"`
	NodeKind  string `json:"node_kind"`
	NodeID    string `json:"node_id"`
	CreatedAt int64  `json:"created_at"`
}

// GraphSnapshot is the read-only projection returned to the BFF/UI.
type GraphSnapshot struct {
	ChallengeID string           `json:"challenge_id"`
	Environment string           `json:"environment"`
	Revision    string           `json:"revision"`
	Nodes       []GraphNode      `json:"nodes"`
	Edges       []GraphEdge      `json:"edges"`
	Assets      []ChallengeAsset `json:"assets"`
	Anchors     []AssetAnchor    `json:"anchors"`
	NextCursor  string           `json:"next_cursor,omitempty"`
	HasMore     bool             `json:"has_more"`
}

// GraphPageOptions selects one stable page of the read-only projection.
// Limit <= 0 keeps the full legacy snapshot.
type GraphPageOptions struct {
	Limit  int
	Cursor string
}

const graphSchema = `
CREATE TABLE IF NOT EXISTS hints (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    challenge_id TEXT NOT NULL REFERENCES workbench_challenges (id) ON DELETE CASCADE,
    content      TEXT NOT NULL CHECK (length(trim(content)) > 0),
    author       TEXT NOT NULL DEFAULT 'operator',
    created_at   INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_hints_challenge ON hints(challenge_id, id);

CREATE TABLE IF NOT EXISTS graph_edges (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    challenge_id TEXT NOT NULL REFERENCES workbench_challenges (id) ON DELETE CASCADE,
    src_kind     TEXT NOT NULL CHECK (src_kind IN ('goal','intent','fact','hint','finding')),
    src_id       TEXT NOT NULL,
    rel          TEXT NOT NULL CHECK (rel IN ('spawns','derived_from','yields','proves','supports','contradicts','depends_on')),
    dst_kind     TEXT NOT NULL CHECK (dst_kind IN ('goal','intent','fact','hint','finding')),
    dst_id       TEXT NOT NULL,
    created_at   INTEGER NOT NULL,
    UNIQUE (challenge_id, src_kind, src_id, rel, dst_kind, dst_id)
);
CREATE INDEX IF NOT EXISTS idx_graph_edges_src ON graph_edges(challenge_id, src_kind, src_id);
CREATE INDEX IF NOT EXISTS idx_graph_edges_dst ON graph_edges(challenge_id, dst_kind, dst_id);

CREATE TABLE IF NOT EXISTS challenge_assets (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    challenge_id TEXT NOT NULL REFERENCES workbench_challenges (id) ON DELETE CASCADE,
    kind         TEXT NOT NULL CHECK (kind IN ('attachment','file','binary','endpoint','service','credential','artifact')),
    identity_key TEXT NOT NULL CHECK (length(trim(identity_key)) > 0),
    label        TEXT NOT NULL DEFAULT '',
    payload_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(payload_json)),
    first_seen   INTEGER NOT NULL,
    last_seen    INTEGER NOT NULL,
    UNIQUE (challenge_id, kind, identity_key)
);
CREATE INDEX IF NOT EXISTS idx_challenge_assets_kind ON challenge_assets(challenge_id, kind);

CREATE TABLE IF NOT EXISTS asset_anchors (
    asset_id  INTEGER NOT NULL REFERENCES challenge_assets (id) ON DELETE CASCADE,
    node_kind TEXT NOT NULL,
    node_id   TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (asset_id, node_kind, node_id)
);
CREATE INDEX IF NOT EXISTS idx_asset_anchors_node ON asset_anchors(node_kind, node_id);

DROP VIEW IF EXISTS v_graph_nodes;
CREATE VIEW v_graph_nodes AS
SELECT 'goal' AS kind, c.id AS node_id, c.id AS challenge_id, c.environment,
       c.title AS title, c.description AS content, c.status AS state, c.source AS source,
       1.0 AS confidence, CAST(strftime('%s', c.created_at) AS INTEGER) AS created_at,
       CAST(strftime('%s', c.updated_at) AS INTEGER) AS updated_at
  FROM workbench_challenges c
UNION ALL
SELECT 'intent', CAST(i.id AS TEXT), c.id, c.environment,
       i.direction, i.payload, i.status, 'orchestrator', 1.0, i.created_at, i.updated_at
  FROM intents i JOIN workbench_challenges c
    ON (c.id = i.challenge_id OR (c.external_id <> '' AND c.external_id = i.challenge_id))
UNION ALL
SELECT 'fact', CAST(f.id AS TEXT), c.id, c.environment,
       substr(f.content, 1, 120), f.content, 'open', f.source, f.confidence, f.created_at, f.created_at
  FROM facts f JOIN workbench_challenges c
    ON (c.id = f.challenge_id OR (c.external_id <> '' AND c.external_id = f.challenge_id))
UNION ALL
SELECT 'hint', CAST(h.id AS TEXT), h.challenge_id, c.environment,
       substr(h.content, 1, 120), h.content, 'active', h.author, 1.0, h.created_at, h.created_at
  FROM hints h JOIN workbench_challenges c ON c.id = h.challenge_id
UNION ALL
SELECT 'finding', CAST(g.id AS TEXT), g.challenge_id, c.environment,
       substr(g.flag, 1, 120), g.body, g.status, 'flag_candidate', 1.0, g.created_at, g.updated_at
  FROM flag_candidates g JOIN workbench_challenges c
    ON (c.id = g.challenge_id OR (c.external_id <> '' AND c.external_id = g.challenge_id));
`

func (b *Blackboard) migrateV16() error {
	if _, err := b.db.Exec(graphSchema); err != nil {
		return fmt.Errorf("migrate v16 graph: %w", err)
	}
	if _, err := b.db.Exec(`UPDATE meta SET value=? WHERE key='schema_version'`, currentSchemaVersion); err != nil {
		return err
	}
	return nil
}

type rowQuerier interface {
	QueryRow(query string, args ...any) *sql.Row
}

func (b *Blackboard) getWorkbenchChallenge(q rowQuerier, id string) (WorkbenchChallenge, bool, error) {
	row := q.QueryRow(`SELECT `+workbenchChallengeColumns+` FROM workbench_challenges WHERE id=?`, id)
	c, err := scanWorkbenchChallenge(row)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkbenchChallenge{}, false, nil
	}
	if err != nil {
		return WorkbenchChallenge{}, false, err
	}
	return c, true, nil
}

func (b *Blackboard) findWorkbenchChallenge(q rowQuerier, ref string) (WorkbenchChallenge, bool, error) {
	if c, found, err := b.getWorkbenchChallenge(q, ref); err != nil || found {
		return c, found, err
	}
	row := q.QueryRow(`SELECT `+workbenchChallengeColumns+` FROM workbench_challenges WHERE external_id=? ORDER BY updated_at DESC LIMIT 1`, ref)
	c, err := scanWorkbenchChallenge(row)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkbenchChallenge{}, false, nil
	}
	if err != nil {
		return WorkbenchChallenge{}, false, err
	}
	return c, true, nil
}

func challengeScopeArgs(c WorkbenchChallenge) (string, []any) {
	if c.ExternalID != "" {
		return `(challenge_id=? OR challenge_id=?)`, []any{c.ID, c.ExternalID}
	}
	return `challenge_id=?`, []any{c.ID}
}

func (b *Blackboard) nodeExists(q rowQuerier, c WorkbenchChallenge, kind, nodeID string) (bool, error) {
	switch kind {
	case "goal":
		return nodeID == c.ID, nil
	case "intent", "fact":
		id, err := strconv.ParseInt(nodeID, 10, 64)
		if err != nil || id <= 0 {
			return false, nil
		}
		table := "intents"
		if kind == "fact" {
			table = "facts"
		}
		scope, args := challengeScopeArgs(c)
		var exists int
		query := `SELECT EXISTS(SELECT 1 FROM ` + table + ` WHERE id=? AND ` + scope + `)`
		all := append([]any{id}, args...)
		if err := q.QueryRow(query, all...).Scan(&exists); err != nil {
			return false, err
		}
		return exists == 1, nil
	case "hint":
		id, err := strconv.ParseInt(nodeID, 10, 64)
		if err != nil || id <= 0 {
			return false, nil
		}
		var exists int
		if err := q.QueryRow(`SELECT EXISTS(SELECT 1 FROM hints WHERE id=? AND challenge_id=?)`, id, c.ID).Scan(&exists); err != nil {
			return false, err
		}
		return exists == 1, nil
	case "finding":
		id, err := strconv.ParseInt(nodeID, 10, 64)
		if err != nil || id <= 0 {
			return false, nil
		}
		var exists int
		scope, args := challengeScopeArgs(c)
		query := `SELECT EXISTS(SELECT 1 FROM flag_candidates WHERE id=? AND ` + scope + `)`
		all := append([]any{id}, args...)
		if err := q.QueryRow(query, all...).Scan(&exists); err != nil {
			return false, err
		}
		return exists == 1, nil
	default:
		return false, nil
	}
}

func validRelation(rel, srcKind, dstKind string) bool {
	switch rel {
	case "spawns":
		return srcKind == "goal" && dstKind == "intent"
	case "derived_from":
		return srcKind == "fact" && dstKind == "intent"
	case "yields":
		return srcKind == "intent" && dstKind == "fact"
	case "proves":
		return srcKind == "intent" && (dstKind == "goal" || dstKind == "finding")
	case "supports", "contradicts":
		return srcKind == "fact" && dstKind == "fact"
	case "depends_on":
		return srcKind == "intent" && dstKind == "intent"
	default:
		return false
	}
}

// AddEdge validates and stores one lineage edge. Duplicate edges are idempotent.
func (b *Blackboard) AddEdge(in GraphEdgeInput) (GraphEdge, error) {
	if !graphRelations[in.Rel] || !graphNodeKinds[in.SrcKind] || !graphNodeKinds[in.DstKind] {
		return GraphEdge{}, fmt.Errorf("%w: unsupported edge relation or node kind", ErrGraphInvalidEdge)
	}
	if !validRelation(in.Rel, in.SrcKind, in.DstKind) {
		return GraphEdge{}, fmt.Errorf("%w: %s cannot connect %s to %s", ErrGraphInvalidEdge, in.Rel, in.SrcKind, in.DstKind)
	}
	if in.SrcKind == in.DstKind && strings.TrimSpace(in.SrcID) == strings.TrimSpace(in.DstID) {
		return GraphEdge{}, fmt.Errorf("%w: self loop is not allowed", ErrGraphInvalidEdge)
	}
	if strings.TrimSpace(in.SrcID) == "" || strings.TrimSpace(in.DstID) == "" {
		return GraphEdge{}, fmt.Errorf("%w: endpoint id is required", ErrGraphInvalidEdge)
	}
	tx, err := b.db.Begin()
	if err != nil {
		return GraphEdge{}, err
	}
	defer tx.Rollback()
	challenge, found, err := b.getWorkbenchChallenge(tx, in.ChallengeID)
	if err != nil {
		return GraphEdge{}, err
	}
	if !found {
		return GraphEdge{}, ErrGraphUnknownChallenge
	}
	for _, endpoint := range []struct{ kind, id string }{
		{in.SrcKind, in.SrcID}, {in.DstKind, in.DstID},
	} {
		exists, err := b.nodeExists(tx, challenge, endpoint.kind, endpoint.id)
		if err != nil {
			return GraphEdge{}, err
		}
		if !exists {
			return GraphEdge{}, fmt.Errorf("%w: %s %s", ErrGraphNodeMissing, endpoint.kind, endpoint.id)
		}
	}
	now := time.Now().Unix()
	res, err := tx.Exec(`INSERT INTO graph_edges
		(challenge_id, src_kind, src_id, rel, dst_kind, dst_id, created_at)
		VALUES (?,?,?,?,?,?,?) ON CONFLICT(challenge_id, src_kind, src_id, rel, dst_kind, dst_id) DO NOTHING`,
		challenge.ID, in.SrcKind, in.SrcID, in.Rel, in.DstKind, in.DstID, now)
	if err != nil {
		return GraphEdge{}, err
	}
	affected, _ := res.RowsAffected()
	var edge GraphEdge
	if affected == 0 {
		err = tx.QueryRow(`SELECT id, challenge_id, src_kind, src_id, rel, dst_kind, dst_id, created_at
			FROM graph_edges WHERE challenge_id=? AND src_kind=? AND src_id=? AND rel=? AND dst_kind=? AND dst_id=?`,
			challenge.ID, in.SrcKind, in.SrcID, in.Rel, in.DstKind, in.DstID).
			Scan(&edge.ID, &edge.ChallengeID, &edge.SrcKind, &edge.SrcID, &edge.Rel, &edge.DstKind, &edge.DstID, &edge.CreatedAt)
	} else {
		id, _ := res.LastInsertId()
		edge = GraphEdge{ID: id, ChallengeID: challenge.ID, SrcKind: in.SrcKind, SrcID: in.SrcID,
			Rel: in.Rel, DstKind: in.DstKind, DstID: in.DstID, CreatedAt: now}
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		return GraphEdge{}, err
	}
	return edge, nil
}

// ListEdges returns the edges of one challenge in insertion order.
func (b *Blackboard) ListEdges(challengeID string) ([]GraphEdge, error) {
	challenge, found, err := b.findWorkbenchChallenge(b.db, challengeID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrGraphUnknownChallenge
	}
	rows, err := b.db.Query(`SELECT id, challenge_id, src_kind, src_id, rel, dst_kind, dst_id, created_at
		FROM graph_edges WHERE challenge_id=? ORDER BY id`, challenge.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]GraphEdge, 0)
	for rows.Next() {
		var edge GraphEdge
		if err := rows.Scan(&edge.ID, &edge.ChallengeID, &edge.SrcKind, &edge.SrcID, &edge.Rel, &edge.DstKind, &edge.DstID, &edge.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, edge)
	}
	return items, rows.Err()
}

// AddHint appends one operator hint. Hints never create edges.
func (b *Blackboard) AddHint(challengeID, content, author string) (Hint, error) {
	challenge, found, err := b.findWorkbenchChallenge(b.db, challengeID)
	if err != nil {
		return Hint{}, err
	}
	if !found {
		return Hint{}, ErrGraphUnknownChallenge
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return Hint{}, fmt.Errorf("%w: hint content is required", ErrGraphInvalidEdge)
	}
	if len(content) > 8000 {
		return Hint{}, fmt.Errorf("%w: hint content is too long", ErrGraphInvalidEdge)
	}
	author = strings.TrimSpace(author)
	if author == "" {
		author = "operator"
	}
	now := time.Now().Unix()
	res, err := b.db.Exec(`INSERT INTO hints (challenge_id, content, author, created_at) VALUES (?,?,?,?)`,
		challenge.ID, content, author, now)
	if err != nil {
		return Hint{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Hint{}, err
	}
	return Hint{ID: id, ChallengeID: challenge.ID, Content: content, Author: author, CreatedAt: now}, nil
}

// ListHints returns newest hints for one challenge (or its runtime PID alias).
func (b *Blackboard) ListHints(challengeID string, limit int) ([]Hint, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	challenge, found, err := b.findWorkbenchChallenge(b.db, challengeID)
	if err != nil {
		return nil, err
	}
	scopeID := challengeID
	if found {
		scopeID = challenge.ID
	}
	rows, err := b.db.Query(`SELECT id, challenge_id, content, author, created_at
		FROM hints WHERE challenge_id=? ORDER BY id DESC LIMIT ?`, scopeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Hint, 0)
	for rows.Next() {
		var hint Hint
		if err := rows.Scan(&hint.ID, &hint.ChallengeID, &hint.Content, &hint.Author, &hint.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, hint)
	}
	return items, rows.Err()
}

// UpsertAsset deduplicates a challenge-scoped asset by its program-computed identity.
func (b *Blackboard) UpsertAsset(challengeID, kind, identityKey, label, payloadJSON string) (ChallengeAsset, error) {
	challenge, found, err := b.findWorkbenchChallenge(b.db, challengeID)
	if err != nil {
		return ChallengeAsset{}, err
	}
	if !found {
		return ChallengeAsset{}, ErrGraphUnknownChallenge
	}
	if !graphAssetKinds[kind] || strings.TrimSpace(identityKey) == "" {
		return ChallengeAsset{}, fmt.Errorf("%w: asset kind or identity key is invalid", ErrGraphInvalidAsset)
	}
	if strings.TrimSpace(payloadJSON) == "" {
		payloadJSON = "{}"
	}
	if !json.Valid([]byte(payloadJSON)) {
		return ChallengeAsset{}, fmt.Errorf("%w: payload_json is not valid JSON", ErrGraphInvalidAsset)
	}
	return b.upsertAssetRecord(challenge, kind, identityKey, label, payloadJSON)
}

// AnchorAsset attaches a graph node to an existing challenge asset.
func (b *Blackboard) AnchorAsset(assetID int64, nodeKind, nodeID string) error {
	var asset ChallengeAsset
	err := b.db.QueryRow(`SELECT id, challenge_id, kind, identity_key, label, payload_json, first_seen, last_seen
		FROM challenge_assets WHERE id=?`, assetID).
		Scan(&asset.ID, &asset.ChallengeID, &asset.Kind, &asset.IdentityKey, &asset.Label, &asset.PayloadJSON, &asset.FirstSeen, &asset.LastSeen)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: asset %d does not exist", ErrGraphInvalidAsset, assetID)
	}
	if err != nil {
		return err
	}
	if !graphNodeKinds[nodeKind] {
		return fmt.Errorf("%w: unknown node kind %s", ErrGraphInvalidEdge, nodeKind)
	}
	challenge, found, err := b.getWorkbenchChallenge(b.db, asset.ChallengeID)
	if err != nil {
		return err
	}
	if !found {
		return ErrGraphUnknownChallenge
	}
	exists, err := b.nodeExists(b.db, challenge, nodeKind, nodeID)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("%w: %s %s", ErrGraphNodeMissing, nodeKind, nodeID)
	}
	_, err = b.db.Exec(`INSERT INTO asset_anchors (asset_id, node_kind, node_id, created_at)
		VALUES (?,?,?,?) ON CONFLICT(asset_id, node_kind, node_id) DO NOTHING`,
		assetID, nodeKind, strings.TrimSpace(nodeID), time.Now().Unix())
	return err
}

// GraphSnapshot reads the full challenge graph projection (legacy call shape).
func (b *Blackboard) GraphSnapshot(challengeID string) (GraphSnapshot, error) {
	return b.GraphSnapshotPage(challengeID, GraphPageOptions{})
}

// GraphSnapshotPage reads one stable page of the challenge graph projection.
// revision always hashes the whole projection so pages share one identity.
func (b *Blackboard) GraphSnapshotPage(challengeID string, opts GraphPageOptions) (GraphSnapshot, error) {
	snapshot, err := b.graphSnapshotFull(challengeID)
	if err != nil {
		return GraphSnapshot{}, err
	}
	return paginateGraphSnapshot(snapshot, opts)
}

func (b *Blackboard) graphSnapshotFull(challengeID string) (GraphSnapshot, error) {
	challenge, found, err := b.findWorkbenchChallenge(b.db, challengeID)
	if err != nil {
		return GraphSnapshot{}, err
	}
	if !found {
		return GraphSnapshot{}, ErrGraphUnknownChallenge
	}
	snapshot := GraphSnapshot{
		ChallengeID: challenge.ID,
		Environment: challenge.Environment,
		Nodes:       make([]GraphNode, 0),
		Edges:       make([]GraphEdge, 0),
		Assets:      make([]ChallengeAsset, 0),
		Anchors:     make([]AssetAnchor, 0),
	}
	created := workbenchTimeMillis(challenge.CreatedAt)
	updated := workbenchTimeMillis(challenge.UpdatedAt)
	snapshot.Nodes = append(snapshot.Nodes, GraphNode{
		Kind: "goal", NodeID: challenge.ID, ChallengeID: challenge.ID, Environment: challenge.Environment,
		Title: challenge.Title, Content: challenge.Description, State: challenge.Status, Source: challenge.Source,
		Confidence: 1, CreatedAt: created, UpdatedAt: updated,
	})
	scope, scopeArgs := challengeScopeArgs(challenge)
	intentRows, err := b.db.Query(`SELECT id, direction, kind, payload, status, created_at, updated_at
		FROM intents WHERE `+scope+` ORDER BY id`, scopeArgs...)
	if err != nil {
		return GraphSnapshot{}, err
	}
	for intentRows.Next() {
		var id, createdAt, updatedAt int64
		var direction, kind, payload, status string
		if err := intentRows.Scan(&id, &direction, &kind, &payload, &status, &createdAt, &updatedAt); err != nil {
			intentRows.Close()
			return GraphSnapshot{}, err
		}
		title := strings.TrimSpace(direction)
		if title == "" {
			title = kind
		}
		snapshot.Nodes = append(snapshot.Nodes, GraphNode{Kind: "intent", NodeID: strconv.FormatInt(id, 10),
			ChallengeID: challenge.ID, Environment: challenge.Environment, Title: title, Content: payload,
			State: status, Source: "orchestrator", Confidence: 1, CreatedAt: createdAt, UpdatedAt: updatedAt})
	}
	if err := intentRows.Err(); err != nil {
		intentRows.Close()
		return GraphSnapshot{}, err
	}
	intentRows.Close()
	factRows, err := b.db.Query(`SELECT id, content, source, confidence, created_at
		FROM facts WHERE `+scope+` ORDER BY id`, scopeArgs...)
	if err != nil {
		return GraphSnapshot{}, err
	}
	for factRows.Next() {
		var id, createdAt int64
		var content, source string
		var confidence float64
		if err := factRows.Scan(&id, &content, &source, &confidence, &createdAt); err != nil {
			factRows.Close()
			return GraphSnapshot{}, err
		}
		snapshot.Nodes = append(snapshot.Nodes, GraphNode{Kind: "fact", NodeID: strconv.FormatInt(id, 10),
			ChallengeID: challenge.ID, Environment: challenge.Environment, Title: truncateRunes(content, 120),
			Content: content, State: "open", Source: source, Confidence: confidence, CreatedAt: createdAt, UpdatedAt: createdAt})
	}
	if err := factRows.Err(); err != nil {
		factRows.Close()
		return GraphSnapshot{}, err
	}
	factRows.Close()
	hintRows, err := b.db.Query(`SELECT id, content, author, created_at FROM hints WHERE challenge_id=? ORDER BY id`, challenge.ID)
	if err != nil {
		return GraphSnapshot{}, err
	}
	for hintRows.Next() {
		var id, createdAt int64
		var content, author string
		if err := hintRows.Scan(&id, &content, &author, &createdAt); err != nil {
			hintRows.Close()
			return GraphSnapshot{}, err
		}
		snapshot.Nodes = append(snapshot.Nodes, GraphNode{Kind: "hint", NodeID: strconv.FormatInt(id, 10),
			ChallengeID: challenge.ID, Environment: challenge.Environment, Title: truncateRunes(content, 120),
			Content: content, State: "active", Source: author, Confidence: 1, CreatedAt: createdAt, UpdatedAt: createdAt})
	}
	if err := hintRows.Err(); err != nil {
		hintRows.Close()
		return GraphSnapshot{}, err
	}
	hintRows.Close()
	findingRows, err := b.db.Query(`SELECT id, flag, body, status, created_at, updated_at
		FROM flag_candidates WHERE challenge_id=? ORDER BY id`, challenge.ID)
	if err != nil {
		return GraphSnapshot{}, err
	}
	for findingRows.Next() {
		var id, createdAt, updatedAt int64
		var flag, body, status string
		if err := findingRows.Scan(&id, &flag, &body, &status, &createdAt, &updatedAt); err != nil {
			findingRows.Close()
			return GraphSnapshot{}, err
		}
		snapshot.Nodes = append(snapshot.Nodes, GraphNode{Kind: "finding", NodeID: strconv.FormatInt(id, 10),
			ChallengeID: challenge.ID, Environment: challenge.Environment, Title: truncateRunes(flag, 120),
			Content: body, State: status, Source: "flag_candidate", Confidence: 1, CreatedAt: createdAt, UpdatedAt: updatedAt})
	}
	if err := findingRows.Err(); err != nil {
		findingRows.Close()
		return GraphSnapshot{}, err
	}
	findingRows.Close()
	edges, err := b.ListEdges(challenge.ID)
	if err != nil {
		return GraphSnapshot{}, err
	}
	snapshot.Edges = edges
	assetRows, err := b.db.Query(`SELECT id, challenge_id, kind, identity_key, label, payload_json, first_seen, last_seen
		FROM challenge_assets WHERE challenge_id=? ORDER BY id`, challenge.ID)
	if err != nil {
		return GraphSnapshot{}, err
	}
	for assetRows.Next() {
		var asset ChallengeAsset
		if err := assetRows.Scan(&asset.ID, &asset.ChallengeID, &asset.Kind, &asset.IdentityKey, &asset.Label,
			&asset.PayloadJSON, &asset.FirstSeen, &asset.LastSeen); err != nil {
			assetRows.Close()
			return GraphSnapshot{}, err
		}
		snapshot.Assets = append(snapshot.Assets, asset)
	}
	if err := assetRows.Err(); err != nil {
		assetRows.Close()
		return GraphSnapshot{}, err
	}
	assetRows.Close()
	anchorRows, err := b.db.Query(`SELECT a.asset_id, a.node_kind, a.node_id, a.created_at
		FROM asset_anchors a JOIN challenge_assets c ON c.id = a.asset_id
		WHERE c.challenge_id=? ORDER BY a.asset_id, a.node_kind, a.node_id`, challenge.ID)
	if err != nil {
		return GraphSnapshot{}, err
	}
	for anchorRows.Next() {
		var anchor AssetAnchor
		if err := anchorRows.Scan(&anchor.AssetID, &anchor.NodeKind, &anchor.NodeID, &anchor.CreatedAt); err != nil {
			anchorRows.Close()
			return GraphSnapshot{}, err
		}
		snapshot.Anchors = append(snapshot.Anchors, anchor)
	}
	if err := anchorRows.Err(); err != nil {
		anchorRows.Close()
		return GraphSnapshot{}, err
	}
	anchorRows.Close()
	revisionMaterial, err := json.Marshal(struct {
		Nodes   []GraphNode
		Edges   []GraphEdge
		Assets  []ChallengeAsset
		Anchors []AssetAnchor
	}{snapshot.Nodes, snapshot.Edges, snapshot.Assets, snapshot.Anchors})
	if err != nil {
		return GraphSnapshot{}, err
	}
	sum := sha256.Sum256(revisionMaterial)
	snapshot.Revision = "sha256:" + hex.EncodeToString(sum[:])
	return snapshot, nil
}

type graphCursor struct {
	Version     int    `json:"v"`
	ChallengeID string `json:"c"`
	Revision    string `json:"r"`
	Nodes       int    `json:"n"`
	Edges       int    `json:"e"`
	Assets      int    `json:"a"`
	Anchors     int    `json:"an"`
}

func paginateGraphSnapshot(snapshot GraphSnapshot, opts GraphPageOptions) (GraphSnapshot, error) {
	sortGraphSnapshot(&snapshot)
	if opts.Limit > maxGraphPageLimit {
		return GraphSnapshot{}, fmt.Errorf("%w: limit exceeds %d", ErrGraphInvalidLimit, maxGraphPageLimit)
	}
	if opts.Limit < 0 || (opts.Cursor != "" && opts.Limit <= 0) {
		return GraphSnapshot{}, fmt.Errorf("%w: limit must be positive when paginating", ErrGraphInvalidLimit)
	}
	if opts.Limit == 0 {
		if opts.Cursor != "" {
			return GraphSnapshot{}, fmt.Errorf("%w: cursor requires a positive limit", ErrGraphInvalidLimit)
		}
		snapshot.HasMore = false
		snapshot.NextCursor = ""
		return snapshot, nil
	}
	offsets := graphCursor{Version: graphCursorVersion, ChallengeID: snapshot.ChallengeID, Revision: snapshot.Revision}
	if opts.Cursor != "" {
		decoded, err := decodeGraphCursor(opts.Cursor)
		if err != nil {
			return GraphSnapshot{}, err
		}
		if decoded.ChallengeID != snapshot.ChallengeID {
			return GraphSnapshot{}, fmt.Errorf("%w: cursor belongs to another challenge", ErrGraphInvalidCursor)
		}
		if decoded.Revision != snapshot.Revision {
			return GraphSnapshot{}, fmt.Errorf("%w: graph changed since this cursor was issued", ErrGraphCursorStale)
		}
		offsets = decoded
	}
	if offsets.Nodes < 0 || offsets.Edges < 0 || offsets.Assets < 0 || offsets.Anchors < 0 ||
		offsets.Nodes > len(snapshot.Nodes) || offsets.Edges > len(snapshot.Edges) ||
		offsets.Assets > len(snapshot.Assets) || offsets.Anchors > len(snapshot.Anchors) {
		return GraphSnapshot{}, fmt.Errorf("%w: cursor offsets are out of range", ErrGraphInvalidCursor)
	}
	nodes, nextNodes, moreNodes := pageSlice(snapshot.Nodes, offsets.Nodes, opts.Limit)
	edges, nextEdges, moreEdges := pageSlice(snapshot.Edges, offsets.Edges, opts.Limit)
	assets, nextAssets, moreAssets := pageSlice(snapshot.Assets, offsets.Assets, opts.Limit)
	anchors, nextAnchors, moreAnchors := pageSlice(snapshot.Anchors, offsets.Anchors, opts.Limit)
	snapshot.Nodes = nodes
	snapshot.Edges = edges
	snapshot.Assets = assets
	snapshot.Anchors = anchors
	snapshot.HasMore = moreNodes || moreEdges || moreAssets || moreAnchors
	if snapshot.HasMore {
		next := graphCursor{
			Version: graphCursorVersion, ChallengeID: snapshot.ChallengeID, Revision: snapshot.Revision,
			Nodes: nextNodes, Edges: nextEdges, Assets: nextAssets, Anchors: nextAnchors,
		}
		encoded, err := encodeGraphCursor(next)
		if err != nil {
			return GraphSnapshot{}, err
		}
		snapshot.NextCursor = encoded
	}
	return snapshot, nil
}

func pageSlice[T any](items []T, offset, limit int) ([]T, int, bool) {
	if offset >= len(items) {
		return []T{}, offset, false
	}
	end := offset + limit
	more := false
	if end < len(items) {
		more = true
	} else {
		end = len(items)
	}
	page := make([]T, end-offset)
	copy(page, items[offset:end])
	return page, end, more
}

func encodeGraphCursor(cursor graphCursor) (string, error) {
	payload, err := json.Marshal(cursor)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(payload), nil
}

func decodeGraphCursor(raw string) (graphCursor, error) {
	var cursor graphCursor
	decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil {
		return graphCursor{}, fmt.Errorf("%w: cursor is not valid base64", ErrGraphInvalidCursor)
	}
	if err := json.Unmarshal(decoded, &cursor); err != nil {
		return graphCursor{}, fmt.Errorf("%w: cursor payload is invalid", ErrGraphInvalidCursor)
	}
	if cursor.Version != graphCursorVersion || cursor.ChallengeID == "" || cursor.Revision == "" {
		return graphCursor{}, fmt.Errorf("%w: unsupported cursor payload", ErrGraphInvalidCursor)
	}
	return cursor, nil
}

func sortGraphSnapshot(snapshot *GraphSnapshot) {
	sort.SliceStable(snapshot.Nodes, func(i, j int) bool {
		if snapshot.Nodes[i].Kind != snapshot.Nodes[j].Kind {
			return snapshot.Nodes[i].Kind < snapshot.Nodes[j].Kind
		}
		return compareGraphNodeID(snapshot.Nodes[i].NodeID, snapshot.Nodes[j].NodeID) < 0
	})
	sort.SliceStable(snapshot.Edges, func(i, j int) bool { return snapshot.Edges[i].ID < snapshot.Edges[j].ID })
	sort.SliceStable(snapshot.Assets, func(i, j int) bool { return snapshot.Assets[i].ID < snapshot.Assets[j].ID })
	sort.SliceStable(snapshot.Anchors, func(i, j int) bool {
		if snapshot.Anchors[i].AssetID != snapshot.Anchors[j].AssetID {
			return snapshot.Anchors[i].AssetID < snapshot.Anchors[j].AssetID
		}
		if snapshot.Anchors[i].NodeKind != snapshot.Anchors[j].NodeKind {
			return snapshot.Anchors[i].NodeKind < snapshot.Anchors[j].NodeKind
		}
		return snapshot.Anchors[i].NodeID < snapshot.Anchors[j].NodeID
	})
}

func compareGraphNodeID(left, right string) int {
	leftInt, leftErr := strconv.ParseInt(left, 10, 64)
	rightInt, rightErr := strconv.ParseInt(right, 10, 64)
	if leftErr == nil && rightErr == nil {
		switch {
		case leftInt < rightInt:
			return -1
		case leftInt > rightInt:
			return 1
		default:
			return 0
		}
	}
	return strings.Compare(left, right)
}

// ExportGraph is the CLI-facing alias of GraphSnapshot.
func (b *Blackboard) ExportGraph(challengeID string) (GraphSnapshot, error) {
	return b.GraphSnapshot(challengeID)
}

// ExportGraphPage is the CLI-facing alias of GraphSnapshotPage.
func (b *Blackboard) ExportGraphPage(challengeID string, opts GraphPageOptions) (GraphSnapshot, error) {
	return b.GraphSnapshotPage(challengeID, opts)
}

func truncateRunes(value string, limit int) string {
	if limit <= 0 || len(value) <= limit {
		return value
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

func workbenchTimeMillis(value string) int64 {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return 0
	}
	return parsed.Unix()
}

// autoGraphIntent writes the spawns/derived_from edges for a newly planned intent
// when the runtime challenge maps onto a Workbench challenge.
func (b *Blackboard) autoGraphIntent(runtimeChallengeID string, intentID int64, rationaleFactID int64) error {
	challenge, found, err := b.findWorkbenchChallenge(b.db, runtimeChallengeID)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	if _, err := b.AddEdge(GraphEdgeInput{
		ChallengeID: challenge.ID, SrcKind: "goal", SrcID: challenge.ID,
		Rel: "spawns", DstKind: "intent", DstID: strconv.FormatInt(intentID, 10),
	}); err != nil && !errors.Is(err, ErrGraphInvalidEdge) && !errors.Is(err, ErrGraphNodeMissing) {
		return err
	}
	if rationaleFactID > 0 {
		if _, err := b.AddEdge(GraphEdgeInput{
			ChallengeID: challenge.ID, SrcKind: "fact", SrcID: strconv.FormatInt(rationaleFactID, 10),
			Rel: "derived_from", DstKind: "intent", DstID: strconv.FormatInt(intentID, 10),
		}); err != nil && !errors.Is(err, ErrGraphInvalidEdge) && !errors.Is(err, ErrGraphNodeMissing) {
			return err
		}
	}
	return nil
}

// autoGraphFact writes yields when a fact source names the producing intent.
func (b *Blackboard) autoGraphFact(runtimeChallengeID, source string, factID int64) error {
	if !strings.HasPrefix(source, "intent#") {
		return nil
	}
	intentID, err := strconv.ParseInt(strings.TrimPrefix(source, "intent#"), 10, 64)
	if err != nil || intentID <= 0 {
		return nil
	}
	challenge, found, err := b.findWorkbenchChallenge(b.db, runtimeChallengeID)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	if _, err := b.AddEdge(GraphEdgeInput{
		ChallengeID: challenge.ID, SrcKind: "intent", SrcID: strconv.FormatInt(intentID, 10),
		Rel: "yields", DstKind: "fact", DstID: strconv.FormatInt(factID, 10),
	}); err != nil && !errors.Is(err, ErrGraphInvalidEdge) && !errors.Is(err, ErrGraphNodeMissing) {
		return err
	}
	return nil
}

// autoGraphFinding links a candidate flag back to the intent that yielded its
// source fact, using the allowed intent -> finding "proves" relation.
func (b *Blackboard) autoGraphFinding(runtimeChallengeID string, candidateID, sourceFactID int64) error {
	if sourceFactID <= 0 {
		return nil
	}
	challenge, found, err := b.findWorkbenchChallenge(b.db, runtimeChallengeID)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	rows, err := b.db.Query(`SELECT src_id FROM graph_edges
		WHERE challenge_id=? AND rel='yields' AND src_kind='intent' AND dst_kind='fact' AND dst_id=?
		ORDER BY id`, challenge.ID, strconv.FormatInt(sourceFactID, 10))
	if err != nil {
		return err
	}
	var intentIDs []string
	for rows.Next() {
		var intentID string
		if err := rows.Scan(&intentID); err != nil {
			rows.Close()
			return err
		}
		intentIDs = append(intentIDs, intentID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, intentID := range intentIDs {
		if _, err := b.AddEdge(GraphEdgeInput{
			ChallengeID: challenge.ID, SrcKind: "intent", SrcID: intentID,
			Rel: "proves", DstKind: "finding", DstID: strconv.FormatInt(candidateID, 10),
		}); err != nil && !errors.Is(err, ErrGraphInvalidEdge) && !errors.Is(err, ErrGraphNodeMissing) {
			return err
		}
	}
	return nil
}
