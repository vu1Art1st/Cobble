package blackboard

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Automatic graph extraction is conservative by design. It only recognises
// explicit structured metadata or explicit markers in evidence text; ambiguous
// free text never invents an asset identity. Credential values are never read,
// stored or logged: a credential asset keeps only its kind, account and an
// optional masked reference computed by the caller.

type extractedAsset struct {
	kind        string
	identityKey string
	label       string
	payload     map[string]any
}

var (
	endpointTokenPattern   = regexp.MustCompile(`https?://[^\s"'<>` + "`" + `]+`)
	serviceMarkerPattern   = regexp.MustCompile(`(?i)\bservice=([A-Za-z0-9._:\-\[\]]+):([0-9]{1,5})/([A-Za-z][A-Za-z0-9+\-]*)`)
	credentialMarkerRegexp = regexp.MustCompile(`(?i)\bcredential\(([^)]{1,512})\)`)
	markerPairPattern      = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_]*)=([^\s,)]+)`)
	safeAccountPattern     = regexp.MustCompile(`^[A-Za-z0-9_.@:/+\-]{1,256}$`)
	safeReferencePattern   = regexp.MustCompile(`^[A-Za-z0-9_.@:/+\-*]{1,256}$`)
	sha256HexPattern       = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

var serviceProtocols = map[string]bool{
	"tcp": true, "udp": true, "http": true, "https": true, "tls": true,
	"ssh": true, "smb": true, "rdp": true, "ftp": true, "smtp": true,
	"dns": true, "ldap": true, "mysql": true, "postgres": true, "redis": true,
}

// ExtractFactGraphAssets extracts assets explicitly named by a persisted fact
// and anchors them to that fact. It is all-or-nothing and never blocks intent
// completion when the challenge has no Workbench projection.
func (b *Blackboard) ExtractFactGraphAssets(challengeID string, factID int64, content string) error {
	if factID <= 0 || strings.TrimSpace(content) == "" {
		return nil
	}
	challenge, found, err := b.findWorkbenchChallenge(b.db, challengeID)
	if err != nil || !found {
		return err
	}
	items := extractAssetsFromText(content)
	if len(items) == 0 {
		return nil
	}
	exists, err := b.nodeExists(b.db, challenge, "fact", strconv.FormatInt(factID, 10))
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("%w: fact %d", ErrGraphNodeMissing, factID)
	}
	return b.applyExtractedAssets(challenge, factID, items)
}

// ExtractArtifactGraphAssets extracts assets from persisted artifact metadata
// and anchors them to the optional fact. Unknown artifacts are a no-op.
func (b *Blackboard) ExtractArtifactGraphAssets(challengeID, artifactID string, factID int64) error {
	artifact, err := b.GetArtifact(artifactID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	challenge, found, err := b.findWorkbenchChallenge(b.db, challengeID)
	if err != nil || !found {
		return err
	}
	return b.extractArtifactAssetsForChallenge(challenge, artifact, factID)
}

func (b *Blackboard) extractArtifactAssetsForChallenge(challenge WorkbenchChallenge, artifact Artifact, factID int64) error {
	items := extractAssetsFromArtifact(artifact)
	if len(items) == 0 {
		return nil
	}
	return b.applyExtractedAssets(challenge, factID, items)
}

// applyExtractedAssets writes every asset and anchor in one transaction so a
// failure never leaves a half-written extraction behind.
func (b *Blackboard) applyExtractedAssets(challenge WorkbenchChallenge, factID int64, items []extractedAsset) error {
	tx, err := b.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	nodeID := strconv.FormatInt(factID, 10)
	anchor := factID > 0
	if anchor {
		exists, err := b.nodeExists(tx, challenge, "fact", nodeID)
		if err != nil {
			return err
		}
		if !exists {
			return fmt.Errorf("%w: fact %s", ErrGraphNodeMissing, nodeID)
		}
	}
	now := time.Now().Unix()
	for _, item := range items {
		payload, err := json.Marshal(item.payload)
		if err != nil {
			return err
		}
		asset, err := upsertAssetTx(tx, challenge.ID, item.kind, item.identityKey, item.label, string(payload), now)
		if err != nil {
			return err
		}
		if anchor {
			if _, err := tx.Exec(`INSERT INTO asset_anchors (asset_id, node_kind, node_id, created_at)
				VALUES (?, 'fact', ?, ?) ON CONFLICT(asset_id, node_kind, node_id) DO NOTHING`,
				asset.ID, nodeID, now); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func extractAssetsFromArtifact(artifact Artifact) []extractedAsset {
	items := make([]extractedAsset, 0, 4)
	hash := strings.ToLower(strings.TrimSpace(artifact.SHA256))
	if sha256HexPattern.MatchString(hash) {
		base := filepathBase(artifact.Path)
		if base == "" {
			base = artifact.ArtifactID
		}
		payload := map[string]any{
			"sha256": hash, "artifact_id": artifact.ArtifactID,
			"artifact_kind": artifact.Kind, "bytes": artifact.Bytes,
		}
		items = append(items, extractedAsset{
			kind:        "file",
			identityKey: "sha256:" + hash,
			label:       base,
			payload:     cloneMap(payload),
		})
		if metadataFlag(artifact.Metadata, "binary") {
			binaryPayload := cloneMap(payload)
			if format := metadataString(artifact.Metadata, "binary_format"); format != "" {
				binaryPayload["format"] = format
			}
			items = append(items, extractedAsset{
				kind:        "binary",
				identityKey: "sha256:" + hash,
				label:       base,
				payload:     binaryPayload,
			})
		}
	}
	items = append(items, extractAssetsFromMetadata(artifact.Metadata)...)
	return dedupeExtracted(items)
}

func extractAssetsFromMetadata(raw string) []extractedAsset {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var meta map[string]any
	if err := json.Unmarshal([]byte(raw), &meta); err != nil {
		return nil
	}
	var items []extractedAsset
	collectList := func(keys ...string) []any {
		var out []any
		for _, key := range keys {
			value, ok := meta[key]
			if !ok || value == nil {
				continue
			}
			switch typed := value.(type) {
			case []any:
				out = append(out, typed...)
			case string:
				out = append(out, typed)
			}
		}
		return out
	}
	for _, endpointRaw := range collectList("endpoints", "urls") {
		if raw, ok := endpointRaw.(string); ok {
			if item, ok := endpointAsset(raw); ok {
				items = append(items, item)
			}
		}
	}
	for _, serviceRaw := range collectList("services") {
		switch typed := serviceRaw.(type) {
		case string:
			if item, ok := serviceAssetString(typed); ok {
				items = append(items, item)
			}
		case map[string]any:
			host, _ := typed["host"].(string)
			port := anyInt(typed["port"])
			proto, _ := typed["proto"].(string)
			if item, ok := serviceAsset(host, port, proto); ok {
				items = append(items, item)
			}
		}
	}
	for _, credentialRaw := range collectList("credentials") {
		if typed, ok := credentialRaw.(map[string]any); ok {
			if item, ok := credentialAsset(typed); ok {
				items = append(items, item)
			}
		}
	}
	return items
}

func extractAssetsFromText(text string) []extractedAsset {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	var items []extractedAsset
	for _, raw := range endpointTokenPattern.FindAllString(text, -1) {
		trimmed := strings.TrimRight(raw, ".,;:!?)]}")
		if item, ok := endpointAsset(trimmed); ok {
			items = append(items, item)
		}
	}
	for _, match := range serviceMarkerPattern.FindAllStringSubmatch(text, -1) {
		port, _ := strconv.Atoi(match[2])
		if item, ok := serviceAsset(match[1], port, match[3]); ok {
			items = append(items, item)
		}
	}
	for _, match := range credentialMarkerRegexp.FindAllStringSubmatch(text, -1) {
		fields := map[string]any{}
		for _, pair := range markerPairPattern.FindAllStringSubmatch(match[1], -1) {
			key := strings.ToLower(pair[1])
			// Secret-bearing keys are deliberately ignored.
			switch key {
			case "secret", "value", "password", "token", "apikey", "api_key":
				continue
			}
			fields[key] = pair[2]
		}
		if item, ok := credentialAsset(fields); ok {
			items = append(items, item)
		}
	}
	return dedupeExtracted(items)
}

func endpointAsset(raw string) (extractedAsset, bool) {
	normalized, ok := normalizeEndpoint(raw)
	if !ok {
		return extractedAsset{}, false
	}
	return extractedAsset{
		kind:        "endpoint",
		identityKey: normalized,
		label:       normalized,
		payload:     map[string]any{"endpoint": normalized},
	}, true
}

func normalizeEndpoint(raw string) (string, bool) {
	raw = strings.TrimSpace(strings.TrimRight(raw, ".,;:!?)]}"))
	if raw == "" {
		return "", false
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	hostname := strings.ToLower(parsed.Hostname())
	if hostname == "" || strings.ContainsAny(hostname, " \t\r\n") {
		return "", false
	}
	port := parsed.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	host := hostname
	if strings.Contains(hostname, ":") {
		host = "[" + hostname + "]"
	}
	if port != "" {
		host = host + ":" + port
	}
	endpointPath := parsed.EscapedPath()
	if endpointPath == "" {
		endpointPath = "/"
	}
	// Query and fragment are not identity: drop them instead of hashing an
	// unstable parameter order.
	return scheme + "://" + host + endpointPath, true
}

func serviceAssetString(raw string) (extractedAsset, bool) {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(strings.TrimPrefix(raw, "service://"), "service=")
	parts := strings.SplitN(raw, "/", 2)
	if len(parts) != 2 {
		return extractedAsset{}, false
	}
	host, portText, err := net.SplitHostPort(parts[0])
	if err != nil {
		return extractedAsset{}, false
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		return extractedAsset{}, false
	}
	return serviceAsset(host, port, parts[1])
}

func serviceAsset(host string, port int, proto string) (extractedAsset, bool) {
	host = strings.ToLower(strings.TrimSpace(host))
	proto = strings.ToLower(strings.TrimSpace(proto))
	if host == "" || port < 1 || port > 65535 || !serviceProtocols[proto] {
		return extractedAsset{}, false
	}
	if strings.ContainsAny(host, " \t\r\n/") {
		return extractedAsset{}, false
	}
	formatted := host
	if strings.Contains(host, ":") {
		formatted = "[" + host + "]"
	}
	identity := formatted + ":" + strconv.Itoa(port) + "/" + proto
	return extractedAsset{
		kind:        "service",
		identityKey: identity,
		label:       identity,
		payload:     map[string]any{"host": host, "port": port, "proto": proto},
	}, true
}

func credentialAsset(fields map[string]any) (extractedAsset, bool) {
	kind := strings.TrimSpace(anyString(fields["kind"]))
	account := strings.TrimSpace(anyString(fields["account"]))
	if kind == "" || account == "" {
		return extractedAsset{}, false
	}
	if !safeAccountPattern.MatchString(kind) || !safeAccountPattern.MatchString(account) {
		return extractedAsset{}, false
	}
	payload := map[string]any{"kind": kind, "account": account}
	for _, key := range []string{"ref", "mask"} {
		if value := strings.TrimSpace(anyString(fields[key])); value != "" && safeReferencePattern.MatchString(value) {
			payload[key] = value
		}
	}
	return extractedAsset{
		kind:        "credential",
		identityKey: "credential:" + kind + "/" + account,
		label:       kind + ":" + account,
		payload:     payload,
	}, true
}

func dedupeExtracted(items []extractedAsset) []extractedAsset {
	if len(items) <= 1 {
		return items
	}
	seen := map[string]bool{}
	out := make([]extractedAsset, 0, len(items))
	for _, item := range items {
		key := item.kind + "\x00" + item.identityKey
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, item)
	}
	return out
}

func metadataFlag(raw, key string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	var meta map[string]any
	if err := json.Unmarshal([]byte(raw), &meta); err != nil {
		return false
	}
	value, ok := meta[key]
	if !ok {
		return false
	}
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return strings.EqualFold(strings.TrimSpace(typed), "true")
	default:
		return false
	}
}

func metadataString(raw, key string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var meta map[string]any
	if err := json.Unmarshal([]byte(raw), &meta); err != nil {
		return ""
	}
	value, ok := meta[key].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(value)
}

func filepathBase(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	value = strings.ReplaceAll(value, "\\", "/")
	return path.Base(value)
}

func anyString(value any) string {
	if typed, ok := value.(string); ok {
		return typed
	}
	return ""
}

func anyInt(value any) int {
	switch typed := value.(type) {
	case float64:
		return int(typed)
	case int:
		return typed
	case string:
		parsed, _ := strconv.Atoi(typed)
		return parsed
	default:
		return 0
	}
}

func cloneMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

// upsertAssetTx implements the shared identity merge inside a caller-owned
// transaction. Labels overwrite only when non-empty; payload objects merge
// recursively and array fields (for example tags) union.
func upsertAssetTx(tx *sql.Tx, challengeID, kind, identityKey, label, payloadJSON string, now int64) (ChallengeAsset, error) {
	if !graphAssetKinds[kind] || strings.TrimSpace(identityKey) == "" {
		return ChallengeAsset{}, fmt.Errorf("%w: asset kind or identity key is invalid", ErrGraphInvalidAsset)
	}
	if strings.TrimSpace(payloadJSON) == "" {
		payloadJSON = "{}"
	}
	if !json.Valid([]byte(payloadJSON)) {
		return ChallengeAsset{}, fmt.Errorf("%w: payload_json is not valid JSON", ErrGraphInvalidAsset)
	}
	var existing ChallengeAsset
	err := tx.QueryRow(`SELECT id, challenge_id, kind, identity_key, label, payload_json, first_seen, last_seen
		FROM challenge_assets WHERE challenge_id=? AND kind=? AND identity_key=?`,
		challengeID, kind, identityKey).
		Scan(&existing.ID, &existing.ChallengeID, &existing.Kind, &existing.IdentityKey,
			&existing.Label, &existing.PayloadJSON, &existing.FirstSeen, &existing.LastSeen)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		res, insertErr := tx.Exec(`INSERT INTO challenge_assets
			(challenge_id, kind, identity_key, label, payload_json, first_seen, last_seen)
			VALUES (?,?,?,?,?,?,?)`,
			challengeID, kind, identityKey, label, payloadJSON, now, now)
		if insertErr != nil {
			return ChallengeAsset{}, insertErr
		}
		id, _ := res.LastInsertId()
		return ChallengeAsset{
			ID: id, ChallengeID: challengeID, Kind: kind, IdentityKey: identityKey,
			Label: label, PayloadJSON: payloadJSON, FirstSeen: now, LastSeen: now,
		}, nil
	case err != nil:
		return ChallengeAsset{}, err
	}
	mergedLabel := existing.Label
	if strings.TrimSpace(label) != "" {
		mergedLabel = label
	}
	mergedPayload := mergeAssetPayload(existing.PayloadJSON, payloadJSON)
	if _, err := tx.Exec(`UPDATE challenge_assets SET label=?, payload_json=?, last_seen=? WHERE id=?`,
		mergedLabel, mergedPayload, now, existing.ID); err != nil {
		return ChallengeAsset{}, err
	}
	existing.Label = mergedLabel
	existing.PayloadJSON = mergedPayload
	existing.LastSeen = now
	return existing, nil
}

func mergeAssetPayload(currentJSON, incomingJSON string) string {
	currentJSON = strings.TrimSpace(currentJSON)
	incomingJSON = strings.TrimSpace(incomingJSON)
	if incomingJSON == "" || incomingJSON == "{}" {
		if currentJSON != "" {
			return currentJSON
		}
		return "{}"
	}
	if currentJSON == "" || currentJSON == "{}" {
		return incomingJSON
	}
	var current, incoming any
	if err := json.Unmarshal([]byte(currentJSON), &current); err != nil {
		return incomingJSON
	}
	if err := json.Unmarshal([]byte(incomingJSON), &incoming); err != nil {
		return incomingJSON
	}
	merged := mergeJSONValue(current, incoming)
	encoded, err := json.Marshal(merged)
	if err != nil {
		return incomingJSON
	}
	return string(encoded)
}

func mergeJSONValue(current, incoming any) any {
	currentMap, currentIsMap := current.(map[string]any)
	incomingMap, incomingIsMap := incoming.(map[string]any)
	if currentIsMap && incomingIsMap {
		out := cloneMap(currentMap)
		for key, value := range incomingMap {
			if existing, ok := out[key]; ok {
				out[key] = mergeJSONValue(existing, value)
			} else {
				out[key] = value
			}
		}
		return out
	}
	currentList, currentIsList := current.([]any)
	incomingList, incomingIsList := incoming.([]any)
	if currentIsList && incomingIsList {
		seen := map[string]bool{}
		out := make([]any, 0, len(currentList)+len(incomingList))
		for _, item := range append(append([]any{}, currentList...), incomingList...) {
			encoded, _ := json.Marshal(item)
			key := string(encoded)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, item)
		}
		return out
	}
	if incoming == nil {
		return current
	}
	return incoming
}

// upsertAssetRecord validates and stores one challenge-scoped asset.
func (b *Blackboard) upsertAssetRecord(challenge WorkbenchChallenge, kind, identityKey, label, payloadJSON string) (ChallengeAsset, error) {
	tx, err := b.db.Begin()
	if err != nil {
		return ChallengeAsset{}, err
	}
	defer tx.Rollback()
	asset, err := upsertAssetTx(tx, challenge.ID, kind, identityKey, label, payloadJSON, time.Now().Unix())
	if err != nil {
		return ChallengeAsset{}, err
	}
	if err := tx.Commit(); err != nil {
		return ChallengeAsset{}, err
	}
	return asset, nil
}
