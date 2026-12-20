package blackboard

// Traffic index and content-addressed blob store (schema v19). Core owns both
// the rows and the blobs; the recording proxy and the traffic_* tools are the
// only writers/readers through this package.

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

type AgentTrafficEntry struct {
	ID              int64  `json:"id"`
	SessionID       string `json:"session_id"`
	RootSessionID   string `json:"root_session_id"`
	Method          string `json:"method"`
	Scheme          string `json:"scheme"`
	Host            string `json:"host"`
	Port            string `json:"port"`
	Path            string `json:"path"`
	URL             string `json:"url"`
	Status          int    `json:"status"`
	ReqHeadersJSON  string `json:"req_headers_json"`
	RespHeadersJSON string `json:"resp_headers_json"`
	ReqBodySHA256   string `json:"req_body_sha256"`
	RespBodySHA256  string `json:"resp_body_sha256"`
	ReqBodyText     string `json:"req_body_text,omitempty"`
	RespBodyText    string `json:"resp_body_text,omitempty"`
	ReqBytes        int64  `json:"req_bytes"`
	RespBytes       int64  `json:"resp_bytes"`
	ReqPreview      string `json:"req_preview"`
	RespPreview     string `json:"resp_preview"`
	ContentType     string `json:"content_type"`
	DurationMS      int64  `json:"duration_ms"`
	Redacted        bool   `json:"redacted"`
	Error           string `json:"error"`
	CreatedAt       int64  `json:"created_at"`
}

type AgentTrafficFilter struct {
	SessionID     string
	RootSessionID string
	Scope         string // session (default) | root | global
	Host          string
	Query         string
	Method        string
	Status        int
	Limit         int
	Offset        int
	Since         int64
}

const agentTrafficCols = `id, session_id, root_session_id, method, scheme, host, port, path, url, status,
	req_headers_json, resp_headers_json, req_body_sha256, resp_body_sha256, req_body_text, resp_body_text,
	req_bytes, resp_bytes, req_preview, resp_preview, content_type, duration_ms, redacted, error, created_at`

func scanAgentTrafficEntry(sc interface{ Scan(...any) error }) (AgentTrafficEntry, error) {
	var e AgentTrafficEntry
	var redacted int
	err := sc.Scan(&e.ID, &e.SessionID, &e.RootSessionID, &e.Method, &e.Scheme, &e.Host, &e.Port, &e.Path, &e.URL, &e.Status,
		&e.ReqHeadersJSON, &e.RespHeadersJSON, &e.ReqBodySHA256, &e.RespBodySHA256, &e.ReqBodyText, &e.RespBodyText,
		&e.ReqBytes, &e.RespBytes, &e.ReqPreview, &e.RespPreview, &e.ContentType, &e.DurationMS, &redacted, &e.Error, &e.CreatedAt)
	e.Redacted = redacted != 0
	return e, err
}

// InsertAgentTraffic stores one exchange and its content-addressed bodies. It
// returns the assigned entry id. Any body larger than maxBody is truncated (and
// flagged via the blob row) before storage.
func (b *Blackboard) InsertAgentTraffic(e AgentTrafficEntry, reqBody, respBody []byte, maxBody int) (int64, error) {
	if e.CreatedAt == 0 {
		e.CreatedAt = time.Now().Unix()
	}
	if e.ReqHeadersJSON == "" {
		e.ReqHeadersJSON = "{}"
	}
	if e.RespHeadersJSON == "" {
		e.RespHeadersJSON = "{}"
	}
	if maxBody <= 0 {
		maxBody = 256 * 1024
	}
	tx, err := b.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	storeBlob := func(data []byte) (string, int, error) {
		if len(data) == 0 {
			return "", 0, nil
		}
		truncated := 0
		if len(data) > maxBody {
			data = data[:maxBody]
			truncated = 1
		}
		sum := sha256.Sum256(data)
		sha := hex.EncodeToString(sum[:])
		if _, err := tx.Exec(`INSERT INTO agent_traffic_blobs(sha256, data, bytes, truncated, created_at) VALUES(?,?,?,?,?)
			ON CONFLICT(sha256) DO NOTHING`, sha, data, len(data), truncated, time.Now().Unix()); err != nil {
			return "", 0, err
		}
		return sha, len(data), nil
	}
	reqSHA, reqLen, err := storeBlob(reqBody)
	if err != nil {
		return 0, err
	}
	respSHA, respLen, err := storeBlob(respBody)
	if err != nil {
		return 0, err
	}
	if e.ReqBytes == 0 {
		e.ReqBytes = int64(reqLen)
	}
	if e.RespBytes == 0 {
		e.RespBytes = int64(respLen)
	}
	if e.ReqBodySHA256 == "" {
		e.ReqBodySHA256 = reqSHA
	}
	if e.RespBodySHA256 == "" {
		e.RespBodySHA256 = respSHA
	}
	res, err := tx.Exec(`INSERT INTO agent_traffic_entries(session_id, root_session_id, method, scheme, host, port, path, url, status,
		req_headers_json, resp_headers_json, req_body_sha256, resp_body_sha256, req_body_text, resp_body_text,
		req_bytes, resp_bytes, req_preview, resp_preview, content_type, duration_ms, redacted, error, created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		e.SessionID, e.RootSessionID, e.Method, e.Scheme, e.Host, e.Port, e.Path, e.URL, e.Status,
		e.ReqHeadersJSON, e.RespHeadersJSON, e.ReqBodySHA256, e.RespBodySHA256, e.ReqBodyText, e.RespBodyText,
		e.ReqBytes, e.RespBytes, e.ReqPreview, e.RespPreview, e.ContentType, e.DurationMS, boolInt(e.Redacted), e.Error, e.CreatedAt)
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

func sqlLikePattern(q string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + replacer.Replace(strings.ToLower(q)) + "%"
}

// SearchAgentTraffic returns lightweight index rows plus the total match count.
func (b *Blackboard) SearchAgentTraffic(f AgentTrafficFilter) ([]AgentTrafficEntry, int, error) {
	if f.Limit <= 0 || f.Limit > 100 {
		f.Limit = 20
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	var where []string
	var args []any
	switch f.Scope {
	case "global":
	case "root":
		where = append(where, `root_session_id=?`)
		args = append(args, f.RootSessionID)
	default:
		where = append(where, `session_id=?`)
		args = append(args, f.SessionID)
	}
	if h := strings.ToLower(strings.TrimSpace(f.Host)); h != "" {
		if strings.Contains(h, "*") {
			where = append(where, `LOWER(host) LIKE ? ESCAPE '\'`)
			args = append(args, sqlLikePattern(strings.ReplaceAll(h, "*", "")))
		} else {
			where = append(where, `LOWER(host)=?`)
			args = append(args, h)
		}
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		p := sqlLikePattern(q)
		where = append(where, `(LOWER(url) LIKE ? ESCAPE '\' OR LOWER(req_body_text) LIKE ? ESCAPE '\' OR LOWER(resp_body_text) LIKE ? ESCAPE '\' OR LOWER(req_preview) LIKE ? ESCAPE '\' OR LOWER(resp_preview) LIKE ? ESCAPE '\')`)
		args = append(args, p, p, p, p, p)
	}
	if m := strings.ToUpper(strings.TrimSpace(f.Method)); m != "" {
		where = append(where, `method=?`)
		args = append(args, m)
	}
	if f.Status > 0 {
		where = append(where, `status=?`)
		args = append(args, f.Status)
	}
	if f.Since > 0 {
		where = append(where, `created_at>=?`)
		args = append(args, f.Since)
	}
	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := b.db.QueryRow(`SELECT COUNT(*) FROM agent_traffic_entries`+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	queryArgs := append(append([]any{}, args...), f.Limit, f.Offset)
	rows, err := b.db.Query(`SELECT `+agentTrafficCols+` FROM agent_traffic_entries`+clause+` ORDER BY id DESC LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []AgentTrafficEntry
	for rows.Next() {
		e, err := scanAgentTrafficEntry(rows)
		if err != nil {
			return nil, 0, err
		}
		// Lightweight list: bodies are loaded only by GetAgentTraffic.
		e.ReqBodyText = ""
		e.RespBodyText = ""
		out = append(out, e)
	}
	return out, total, rows.Err()
}

func (b *Blackboard) GetAgentTraffic(id int64) (AgentTrafficEntry, bool, error) {
	e, err := scanAgentTrafficEntry(b.db.QueryRow(`SELECT `+agentTrafficCols+` FROM agent_traffic_entries WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return AgentTrafficEntry{}, false, nil
	}
	if err != nil {
		return AgentTrafficEntry{}, false, err
	}
	return e, true, nil
}

func (b *Blackboard) GetAgentTrafficBlob(sha string) ([]byte, bool, bool, error) {
	var data []byte
	var truncated int
	err := b.db.QueryRow(`SELECT data, truncated FROM agent_traffic_blobs WHERE sha256=?`, sha).Scan(&data, &truncated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, false, nil
	}
	if err != nil {
		return nil, false, false, err
	}
	return data, true, truncated != 0, nil
}

type AgentTrafficStats struct {
	Entries   int   `json:"entries"`
	BlobCount int   `json:"blob_count"`
	BlobBytes int64 `json:"blob_bytes"`
	OldestAt  int64 `json:"oldest_at"`
	NewestAt  int64 `json:"newest_at"`
}

func (b *Blackboard) AgentTrafficStats() (AgentTrafficStats, error) {
	var s AgentTrafficStats
	if err := b.db.QueryRow(`SELECT COUNT(*), COALESCE(MIN(created_at),0), COALESCE(MAX(created_at),0) FROM agent_traffic_entries`).
		Scan(&s.Entries, &s.OldestAt, &s.NewestAt); err != nil {
		return s, err
	}
	if err := b.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(bytes),0) FROM agent_traffic_blobs`).Scan(&s.BlobCount, &s.BlobBytes); err != nil {
		return s, err
	}
	return s, nil
}

// CleanupAgentTraffic enforces retention, entry-count and blob-quota limits.
// It returns the number of deleted entries and blobs.
func (b *Blackboard) CleanupAgentTraffic(retainSeconds int64, maxEntries int, maxBlobBytes int64) (int, int, error) {
	tx, err := b.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	deletedEntries, deletedBlobs := 0, 0
	if retainSeconds > 0 {
		cutoff := time.Now().Unix() - retainSeconds
		res, err := tx.Exec(`DELETE FROM agent_traffic_entries WHERE created_at < ?`, cutoff)
		if err != nil {
			return 0, 0, err
		}
		n, _ := res.RowsAffected()
		deletedEntries += int(n)
	}
	if maxEntries > 0 {
		res, err := tx.Exec(`DELETE FROM agent_traffic_entries WHERE id IN (
			SELECT id FROM agent_traffic_entries ORDER BY id DESC LIMIT -1 OFFSET ?)`, maxEntries)
		if err != nil {
			return 0, 0, err
		}
		n, _ := res.RowsAffected()
		deletedEntries += int(n)
	}
	// Delete blobs no longer referenced by any entry or by the request/response
	// text columns (which hold only bounded previews).
	res, err := tx.Exec(`DELETE FROM agent_traffic_blobs WHERE sha256 NOT IN (
		SELECT req_body_sha256 FROM agent_traffic_entries WHERE req_body_sha256!=''
		UNION SELECT resp_body_sha256 FROM agent_traffic_entries WHERE resp_body_sha256!='')`)
	if err != nil {
		return 0, 0, err
	}
	n, _ := res.RowsAffected()
	deletedBlobs += int(n)
	if maxBlobBytes > 0 {
		for {
			var total int64
			if err := tx.QueryRow(`SELECT COALESCE(SUM(bytes),0) FROM agent_traffic_blobs`).Scan(&total); err != nil {
				return 0, 0, err
			}
			if total <= maxBlobBytes {
				break
			}
			var oldest int64
			if err := tx.QueryRow(`SELECT id FROM agent_traffic_entries ORDER BY id ASC LIMIT 1`).Scan(&oldest); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					break
				}
				return 0, 0, err
			}
			if _, err := tx.Exec(`DELETE FROM agent_traffic_entries WHERE id=?`, oldest); err != nil {
				return 0, 0, err
			}
			deletedEntries++
			if _, err := tx.Exec(`DELETE FROM agent_traffic_blobs WHERE sha256 NOT IN (
				SELECT req_body_sha256 FROM agent_traffic_entries WHERE req_body_sha256!=''
				UNION SELECT resp_body_sha256 FROM agent_traffic_entries WHERE resp_body_sha256!='')`); err != nil {
				return 0, 0, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return deletedEntries, deletedBlobs, nil
}

// PurgeAgentTraffic removes every entry and blob (operator action / disable).
func (b *Blackboard) PurgeAgentTraffic() error {
	tx, err := b.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM agent_traffic_entries`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM agent_traffic_blobs`); err != nil {
		return err
	}
	return tx.Commit()
}

// AgentTrafficErrorSummary is used by tests/status surfaces.
func AgentTrafficErrorSummary(err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprintf("traffic: %v", err)
}

// TrafficBlobInScope reports whether a blob is referenced by at least one
// traffic entry visible in the given scope. Used by traffic_blob to prevent
// reading another session's body by hash.
func (b *Blackboard) TrafficBlobInScope(scope, sessionID, rootSessionID, sha string) (bool, error) {
	clause := `session_id=?`
	arg := sessionID
	switch scope {
	case "global":
		clause, arg = `1=1`, ""
	case "root":
		clause, arg = `root_session_id=?`, rootSessionID
	}
	query := `SELECT COUNT(*) FROM agent_traffic_entries WHERE ` + clause + ` AND (req_body_sha256=? OR resp_body_sha256=?)`
	var n int
	var err error
	if scope == "global" {
		err = b.db.QueryRow(query, sha, sha).Scan(&n)
	} else {
		err = b.db.QueryRow(query, arg, sha, sha).Scan(&n)
	}
	return n > 0, err
}
