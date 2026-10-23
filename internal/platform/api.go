package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// Problem is one entry of the challenge list. The platform schema is still
// loosely specified, so the raw JSON is preserved alongside typed fields.
type Problem struct {
	PID           string          `json:"pid"`
	Title         string          `json:"title"`
	Score         int             `json:"score"`
	Tags          []string        `json:"tags"`
	AlreadySolved bool            `json:"already_solved"`
	Raw           json.RawMessage `json:"-"`
}

// UnmarshalJSON accepts both the documented tags field and the contest
// platform's actual tag field.
func (p *Problem) UnmarshalJSON(data []byte) error {
	var wire struct {
		PID           string   `json:"pid"`
		Title         string   `json:"title"`
		Score         int      `json:"score"`
		Tags          []string `json:"tags"`
		Tag           []string `json:"tag"`
		AlreadySolved bool     `json:"already_solved"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	p.PID, p.Title, p.Score, p.AlreadySolved = wire.PID, wire.Title, wire.Score, wire.AlreadySolved
	p.Tags = wire.Tags
	if len(p.Tags) == 0 {
		p.Tags = wire.Tag
	}
	return nil
}

// Attachment is one downloadable file referenced by a challenge.
type Attachment struct {
	URL  string `json:"url"`
	Name string `json:"name"`
}

// ChallengeDetail is the typed projection of /api/challenge/query.
type ChallengeDetail struct {
	PID              string          `json:"pid"`
	Title            string          `json:"title"`
	Description      string          `json:"-"`
	Score            int             `json:"score"`
	Tags             []string        `json:"tags"`
	EnableSubmitFlag bool            `json:"enable_submit_flag"`
	AlreadySolved    bool            `json:"already_solved"`
	Attachments      []Attachment    `json:"attachments"`
	Raw              json.RawMessage `json:"-"`
}

// UnmarshalJSON bridges the archived contest schema (`desc`, `tag`) to the
// internal field names and extracts Markdown download links when the platform
// does not return a structured attachments array.
func (d *ChallengeDetail) UnmarshalJSON(data []byte) error {
	var wire struct {
		PID              string       `json:"pid"`
		Title            string       `json:"title"`
		Description      string       `json:"description"`
		Desc             string       `json:"desc"`
		Score            int          `json:"score"`
		Tags             []string     `json:"tags"`
		Tag              []string     `json:"tag"`
		EnableSubmitFlag bool         `json:"enable_submit_flag"`
		AlreadySolved    bool         `json:"already_solved"`
		Attachments      []Attachment `json:"attachments"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	d.PID = wire.PID
	d.Title = wire.Title
	d.Description = wire.Description
	if d.Description == "" {
		d.Description = wire.Desc
	}
	d.Score = wire.Score
	d.Tags = wire.Tags
	if len(d.Tags) == 0 {
		d.Tags = wire.Tag
	}
	d.EnableSubmitFlag = wire.EnableSubmitFlag
	d.AlreadySolved = wire.AlreadySolved
	d.Attachments = wire.Attachments
	if len(d.Attachments) == 0 {
		d.Attachments = extractMarkdownAttachments(d.Description)
	}
	return nil
}

var markdownLinkRE = regexp.MustCompile(`\[([^\]]+)\]\((https?://[^)\s]+)\)`)

func extractMarkdownAttachments(description string) []Attachment {
	matches := markdownLinkRE.FindAllStringSubmatch(description, -1)
	out := make([]Attachment, 0, len(matches))
	for _, m := range matches {
		url := strings.TrimRight(m[2], ".,;")
		name := strings.TrimSpace(m[1])
		if name == "" {
			name = path.Base(url)
		}
		out = append(out, Attachment{URL: url, Name: name})
	}
	return out
}

// SubmitResult is the outcome of a flag submission.
type SubmitResult struct {
	Err   *string `json:"err"`
	Score int     `json:"score"`
	Msg   string  `json:"msg"`
}

// ListChallenges fetches the current challenge set (problem_type=CTF). A
// missing/expired session triggers exactly one bounded re-login cycle.
func (c *Client) ListChallenges(ctx context.Context) ([]Problem, error) {
	body, err := c.do(ctx, http.MethodGet, c.cfg.Endpoints.List, nil,
		url.Values{"problem_type": {c.cfg.ProblemType}}, true)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Err      *string           `json:"err"`
		Problems []json.RawMessage `json:"problems"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("platform: decode challenge list: %w", err)
	}
	problems := make([]Problem, 0, len(resp.Problems))
	for _, raw := range resp.Problems {
		var p Problem
		if err := json.Unmarshal(raw, &p); err != nil {
			continue // skip malformed entries; never fail the whole round
		}
		p.Raw = raw
		if p.PID != "" {
			if err := ValidateObjectID(p.PID); err != nil {
				continue // invalid pid: unusable, skip
			}
		}
		problems = append(problems, p)
	}
	return problems, nil
}

// ChallengeDetail fetches the full detail document for one challenge.
func (c *Client) ChallengeDetail(ctx context.Context, pid string) (*ChallengeDetail, error) {
	if err := ValidateObjectID(pid); err != nil {
		return nil, err
	}
	body, err := c.do(ctx, http.MethodGet, c.cfg.Endpoints.Query, nil,
		url.Values{"pid": {pid}}, true)
	if err != nil {
		return nil, err
	}
	var d ChallengeDetail
	if err := json.Unmarshal(body, &d); err != nil {
		return nil, fmt.Errorf("platform: decode challenge detail: %w", err)
	}
	d.Raw = body
	d.PID = pid
	return &d, nil
}

// SubmitFlag submits a candidate flag for one challenge.
func (c *Client) SubmitFlag(ctx context.Context, pid, flag string) (*SubmitResult, error) {
	if err := ValidateObjectID(pid); err != nil {
		return nil, err
	}
	form := url.Values{"pid": {pid}, "flag": {flag}}
	body, err := c.do(ctx, http.MethodPost, c.cfg.Endpoints.Submit, form, nil, true)
	if err != nil {
		return nil, err
	}
	var res SubmitResult
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, fmt.Errorf("platform: decode submit result: %w", err)
	}
	if res.Err != nil {
		return nil, &APIError{ErrCode: *res.Err, Msg: res.Msg}
	}
	return &res, nil
}

// DownloadAttachment streams rawURL into destDir with a strict target check:
// same-origin (or explicitly whitelisted host), no link-local/metadata
// addresses, no path traversal, no partial files left behind.
func (c *Client) DownloadAttachment(ctx context.Context, rawURL, destDir string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("platform: bad attachment URL: %w", err)
	}
	if !u.IsAbs() {
		base, baseErr := url.Parse(c.cfg.BaseURL)
		if baseErr != nil {
			return "", fmt.Errorf("platform: bad base URL: %w", baseErr)
		}
		u = base.ResolveReference(u)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("%w: scheme %q not allowed", ErrForbiddenHost, u.Scheme)
	}
	if !c.hostAllowed(u) {
		return "", fmt.Errorf("%w: %q is not same-origin or whitelisted", ErrForbiddenHost, u.Host)
	}

	name := path.Base(u.Path)
	if name == "" || name == "." || name == "/" || strings.ContainsAny(name, `\/`) || name == ".." {
		return "", fmt.Errorf("platform: attachment URL has no usable filename")
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}
	dest := filepath.Join(destDir, name)
	if err := ensureWithin(destDir, dest); err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/octet-stream")
	c.setCookieHeader(req)
	resp, err := c.hc.Do(req)
	if err != nil {
		return "", fmt.Errorf("platform: download: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", &APIError{StatusCode: resp.StatusCode, ErrCode: fmt.Sprintf("http_%d", resp.StatusCode)}
	}

	tmp := dest + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	n, copyErr := io.Copy(f, io.LimitReader(resp.Body, c.cfg.MaxAttachBytes+1))
	closeErr := f.Close()
	if copyErr == nil && n > c.cfg.MaxAttachBytes {
		copyErr = fmt.Errorf("platform: attachment exceeds %d bytes", c.cfg.MaxAttachBytes)
	}
	if copyErr != nil {
		os.Remove(tmp)
		return "", copyErr
	}
	if closeErr != nil {
		os.Remove(tmp)
		return "", closeErr
	}
	if err := os.Rename(tmp, dest); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return dest, nil
}

// hostAllowed enforces the network policy: attachments may only come from
// the platform origin or explicit whitelist hosts. Link-local (169.254.0.0/16,
// including the cloud metadata endpoint) is always denied.
func (c *Client) hostAllowed(u *url.URL) bool {
	host := u.Hostname()
	if strings.HasPrefix(host, "169.254.") || host == "metadata.google.internal" {
		return false
	}
	if ip := net.ParseIP(host); ip != nil && (ip.IsLinkLocalUnicast() || ip.IsUnspecified()) {
		return false
	}
	base, err := url.Parse(c.cfg.BaseURL)
	if err != nil {
		return false
	}
	if strings.EqualFold(u.Host, base.Host) {
		return true
	}
	for _, allowed := range c.cfg.AllowHosts {
		if strings.EqualFold(u.Host, allowed) {
			return true
		}
	}
	return false
}

// ensureWithin verifies that candidate resolves inside root even after
// symlink evaluation, mirroring the plan's resolve() requirement.
func ensureWithin(root, candidate string) error {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return err
	}
	absCand, err := filepath.Abs(candidate)
	if err != nil {
		return err
	}
	// The candidate may not exist yet; evaluate the deepest existing parent.
	dir, file := filepath.Split(absCand)
	realDir, err := filepath.EvalSymlinks(filepath.Clean(dir))
	if err != nil {
		return err
	}
	realCand := filepath.Join(realDir, file)
	rel, err := filepath.Rel(realRoot, realCand)
	if err != nil {
		return err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("platform: resolved path %q escapes workdir %q", realCand, realRoot)
	}
	return nil
}
