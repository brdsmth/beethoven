// Package store persists sessions, the prompt queue, the per-session event
// log, automations and secrets in one SQLite file.
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/brdsmth/beethoven/internal/agent"
	"github.com/brdsmth/beethoven/internal/aidlc"
	"io/fs"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

var ErrNotFound = errors.New("not found")

// Store wraps two pools over the same file: a single-connection writer, which
// serializes writes (and so makes event sequence assignment atomic), and a
// read pool that WAL mode lets run alongside it.
type Store struct {
	w, r *sql.DB
	key  []byte
}

func Open(path string, secretKey []byte) (*Store, error) {
	if len(secretKey) != 32 {
		return nil, errors.New("store: secret key must be 32 bytes")
	}
	dsn := "file:" + path + "?_pragma=busy_timeout(10000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	w, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	w.SetMaxOpenConns(1)
	if err := migrate(w); err != nil {
		w.Close()
		return nil, fmt.Errorf("store: %s: %w", path, err)
	}
	// WAL mode persists in the file, so it is set once, and only after
	// migrate has made sure the file is ours.
	if _, err := w.Exec(`PRAGMA journal_mode = WAL`); err != nil {
		w.Close()
		return nil, err
	}
	r, err := sql.Open("sqlite", dsn+"&_pragma=query_only(1)")
	if err != nil {
		w.Close()
		return nil, err
	}
	r.SetMaxOpenConns(8)
	return &Store{w: w, r: r, key: secretKey}, nil
}

func (s *Store) Close() error { return errors.Join(s.r.Close(), s.w.Close()) }

// migrate applies the migrations db hasn't had, in name order, each in its
// own transaction, recording each by name in schema_migrations. Recording
// names rather than a count lets branches developed side by side each add
// migrations. A database with tables but no record was created by
// something else, and is refused untouched.
func migrate(db *sql.DB) error { return migrateFrom(db, migrations, "migrations") }

func migrateFrom(db *sql.DB, files fs.FS, dir string) error {
	names, err := fs.Glob(files, dir+"/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	var version, tables int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE tbl_name != 'schema_migrations'`).Scan(&tables); err != nil {
		return err
	}
	if version == 0 && tables > 0 {
		return errors.New("not a beethoven database; move it aside or use another data directory")
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (name TEXT PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		return err
	}
	applied := map[string]bool{}
	rows, err := db.Query(`SELECT name FROM schema_migrations`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return err
		}
		applied[name] = true
	}
	rows.Close()
	base := func(name string) string { return strings.TrimPrefix(name, dir+"/") }
	if len(applied) == 0 && version > 0 {
		if err := recordCounted(db, names, version, base); err != nil {
			return err
		}
		return migrateFrom(db, files, dir)
	}
	for _, name := range names {
		if applied[base(name)] {
			continue
		}
		body, _ := fs.ReadFile(files, name)
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(string(body)); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", name, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations (name, applied_at) VALUES (?, ?)`, base(name), time.Now().Unix()); err != nil {
			tx.Rollback()
			return err
		}
		// user_version still counts them, so an older build sees a database it
		// can't run as already migrated rather than someone else's.
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, len(applied)+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		applied[base(name)] = true
	}
	return nil
}

// countedByTable names migrations that databases from before names were
// recorded can't be trusted to have run by position, with a table each
// creates. 016_links and 016_personal_teams were merged from separate
// branches; a database counted to 16 ran whichever its build sorted 16th.
var countedByTable = map[string]string{
	"016_links.sql":          "session_links",
	"016_personal_teams.sql": "session_shares",
}

// recordCounted records the migrations a database from before names were
// recorded had, when its user_version counted how many had run: the first
// version of them by position, except those countedByTable judges by
// whether their table exists.
func recordCounted(db *sql.DB, names []string, version int, base func(string) string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	for i, name := range names {
		ran := i < version
		if table, ok := countedByTable[base(name)]; ok {
			var n int
			if err := tx.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&n); err != nil {
				return err
			}
			ran = n > 0
		}
		if !ran {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations (name, applied_at) VALUES (?, ?)`, base(name), now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// NewID returns a short random lowercase identifier.
func NewID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))[:12]
}

type Author struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// RepoRef is a repository in a workspace. Each is cloned to
// /workspace/<name>; the first in a list is the primary.
type RepoRef struct {
	Repo       string `json:"repo"`        // owner/name
	BaseBranch string `json:"base_branch"` // "" = the repository's default branch
	PRURL      string `json:"pr_url,omitempty"`
	// ID is the git host's id for the repository, on projects' repositories
	// once the host confirmed them: it outlives a rename. Only the server sets it.
	ID int64 `json:"id,omitempty"`
}

// Dir is the repository's checkout directory under /workspace.
func (r RepoRef) Dir() string {
	_, name, _ := strings.Cut(r.Repo, "/")
	return name
}

// RepoNames lists the repositories, primary first.
func RepoNames(refs []RepoRef) []string {
	out := make([]string, len(refs))
	for i, r := range refs {
		out[i] = r.Repo
	}
	return out
}

func encodeRepos(refs []RepoRef) string {
	if refs == nil {
		refs = []RepoRef{}
	}
	b, _ := json.Marshal(refs)
	return string(b)
}

func decodeRepos(s string) []RepoRef {
	refs := []RepoRef{}
	json.Unmarshal([]byte(s), &refs)
	return refs
}

// ---------------------------------------------------------------- sessions

type Session struct {
	ID            string      `json:"id"`
	Title         string      `json:"title"`
	Repos         []RepoRef   `json:"repos"`
	EnvironmentID string      `json:"environment_id,omitempty"` // provenance; the environment may since have changed or gone
	Branch        string      `json:"branch"`
	Model         string      `json:"model"`
	Effort        string      `json:"effort"`
	ParentID      string      `json:"parent_id,omitempty"`
	Depth         int         `json:"depth"`
	Source        string      `json:"source"`
	Key           string      `json:"key,omitempty"`
	AutomationID  string      `json:"automation_id,omitempty"`
	Author        Author      `json:"author"`
	AccountID     string      `json:"account_id,omitempty"` // the person it acts for; their GitHub opens its pull requests
	TeamID        string      `json:"team_id,omitempty"`    // the owning team; "" = the workspace
	Visibility    string      `json:"visibility"`           // workspace, team or private
	SharedWith    []string    `json:"shared_with"`          // accounts it is shared with, who may read it too
	Status        string      `json:"status"`
	Sandbox       string      `json:"sandbox"`
	SandboxID     string      `json:"-"`
	AgentSession  string      `json:"-"`
	AgentSpend    agent.Spend `json:"-"` // what its conversation has spent, as the agent last reported
	CostUSD       float64     `json:"cost_usd"`
	Work          *aidlc.Work `json:"work,omitempty"` // the AI-DLC work it is doing, as of its last turn
	Archived      bool        `json:"archived"`
	CreatedAt     time.Time   `json:"created_at"`
	UpdatedAt     time.Time   `json:"updated_at"`
}

// Primary is the session's first repository, if any.
func (x Session) Primary() (RepoRef, bool) {
	if len(x.Repos) == 0 {
		return RepoRef{}, false
	}
	return x.Repos[0], true
}

const sessionCols = `id, title, repos, environment_id, branch, model, effort, COALESCE(parent_id,''), depth,
	source, COALESCE(key,''), COALESCE(automation_id,''), author_name, author_email, account_id, owner_team_id,
	visibility, status, sandbox, sandbox_id, agent_session, cost_usd, archived, created_at, updated_at, work, agent_spend, ` + sharedWithCol

func scanSession(row scanner) (Session, error) {
	var x Session
	var repos, shared, work, spend string
	var created, updated int64
	err := row.Scan(&x.ID, &x.Title, &repos, &x.EnvironmentID, &x.Branch, &x.Model, &x.Effort, &x.ParentID,
		&x.Depth, &x.Source, &x.Key, &x.AutomationID, &x.Author.Name, &x.Author.Email, &x.AccountID, &x.TeamID,
		&x.Visibility, &x.Status, &x.Sandbox,
		&x.SandboxID, &x.AgentSession, &x.CostUSD, &x.Archived, &created, &updated, &work, &spend, &shared)
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrNotFound
	}
	x.Repos, x.SharedWith = decodeRepos(repos), splitShares(shared)
	if work != "" {
		if err := json.Unmarshal([]byte(work), &x.Work); err != nil {
			return x, fmt.Errorf("session %s: work: %w", x.ID, err)
		}
	}
	if spend != "" {
		if err := json.Unmarshal([]byte(spend), &x.AgentSpend); err != nil {
			return x, fmt.Errorf("session %s: agent spend: %w", x.ID, err)
		}
	}
	x.CreatedAt, x.UpdatedAt = fromMS(created), fromMS(updated)
	return x, err
}

func (s *Store) CreateSession(ctx context.Context, x *Session) error {
	now := time.Now()
	x.CreatedAt, x.UpdatedAt = now, now
	if x.Repos == nil {
		x.Repos = []RepoRef{}
	}
	if x.Visibility == "" {
		x.Visibility = VisibilityWorkspace
	}
	if !ValidVisibility(x.Visibility, x.TeamID) {
		return fmt.Errorf("%w: visibility must be workspace, private or, for a team's session, team", ErrInvalid)
	}
	_, err := s.w.ExecContext(ctx, `INSERT INTO sessions (id, title, repos, environment_id, branch, model,
		effort, parent_id, depth, source, key, automation_id, author_name, author_email, account_id, owner_team_id,
		visibility, status, sandbox, sandbox_id, agent_session, cost_usd, archived, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		x.ID, x.Title, encodeRepos(x.Repos), x.EnvironmentID, x.Branch, x.Model, x.Effort, null(x.ParentID),
		x.Depth, x.Source, null(x.Key), null(x.AutomationID), x.Author.Name, x.Author.Email, x.AccountID, x.TeamID,
		x.Visibility, x.Status, x.Sandbox, x.SandboxID, x.AgentSession, x.CostUSD, x.Archived, ms(now), ms(now))
	return err
}

// SaveSession writes the mutable columns of x.
func (s *Store) SaveSession(ctx context.Context, x *Session) error {
	x.UpdatedAt = time.Now()
	var work string
	if x.Work != nil {
		b, err := json.Marshal(x.Work)
		if err != nil {
			return err
		}
		work = string(b)
	}
	spend, err := json.Marshal(x.AgentSpend)
	if err != nil {
		return err
	}
	_, err = s.w.ExecContext(ctx, `UPDATE sessions SET title=?, repos=?, branch=?, model=?, effort=?, visibility=?,
		status=?, sandbox=?, sandbox_id=?, agent_session=?, cost_usd=?, archived=?, updated_at=?, work=?, agent_spend=? WHERE id=?`,
		x.Title, encodeRepos(x.Repos), x.Branch, x.Model, x.Effort, x.Visibility, x.Status, x.Sandbox, x.SandboxID,
		x.AgentSession, x.CostUSD, x.Archived, ms(x.UpdatedAt), work, string(spend), x.ID)
	return err
}

func (s *Store) Session(ctx context.Context, id string) (Session, error) {
	return scanSession(s.r.QueryRowContext(ctx, `SELECT `+sessionCols+` FROM sessions WHERE id=?`, id))
}

func (s *Store) SessionByKey(ctx context.Context, key string) (Session, error) {
	return scanSession(s.r.QueryRowContext(ctx, `SELECT `+sessionCols+` FROM sessions WHERE key=?`, key))
}

type SessionFilter struct {
	ParentID string   // only children of this session
	Archived *bool    // nil = both
	Sandbox  []string // only sessions whose sandbox is in one of these states
	Viewer   *Viewer  // only sessions this viewer may read; nil = all
	Teams    []string // only sessions owned by these teams ("" = the workspace)
	Account  string   // only sessions this person started
	Query    string   // only sessions whose title contains this, ignoring case
	Limit    int
}

func (s *Store) Sessions(ctx context.Context, f SessionFilter) ([]Session, error) {
	q := `SELECT ` + sessionCols + ` FROM sessions WHERE 1=1`
	var args []any
	if f.Viewer != nil {
		pred, pargs := f.Viewer.readable()
		q += ` AND ` + pred
		args = append(args, pargs...)
	}
	if f.Teams != nil {
		q += ` AND owner_team_id IN (` + placeholders(len(f.Teams)) + `)`
		for _, t := range f.Teams {
			args = append(args, t)
		}
	}
	if f.Account != "" {
		q += ` AND account_id=?`
		args = append(args, f.Account)
	}
	if f.Archived != nil {
		q += ` AND archived=?`
		args = append(args, *f.Archived)
	}
	if f.Query != "" {
		q += ` AND title LIKE ? ESCAPE '\'`
		args = append(args, "%"+likeEscaper.Replace(f.Query)+"%")
	}
	if f.ParentID != "" {
		q += ` AND parent_id=?`
		args = append(args, f.ParentID)
	}
	if len(f.Sandbox) > 0 {
		q += ` AND sandbox IN (?` + strings.Repeat(",?", len(f.Sandbox)-1) + `)`
		for _, v := range f.Sandbox {
			args = append(args, v)
		}
	}
	if f.Limit <= 0 {
		f.Limit = 200
	}
	q += ` ORDER BY updated_at DESC LIMIT ?`
	args = append(args, f.Limit)
	return query(ctx, s.r, scanSession, q, args...)
}

// likeEscaper escapes LIKE's wildcards, so a query matches literally.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// ----------------------------------------------------------------- prompts

const (
	Queued    = "queued"
	Running   = "running"
	Done      = "done"
	Failed    = "failed"
	Cancelled = "cancelled"
)

type Prompt struct {
	ID           string     `json:"id"`
	SessionID    string     `json:"session_id"`
	Content      string     `json:"content"`
	Model        string     `json:"model,omitempty"`
	Effort       string     `json:"effort,omitempty"`
	Author       Author     `json:"author"`
	AccountID    string     `json:"account_id,omitempty"`
	Source       string     `json:"source"`
	AutomationID string     `json:"automation_id,omitempty"`
	DedupKey     string     `json:"-"`
	Status       string     `json:"status"`
	Error        string     `json:"error,omitempty"`
	Result       string     `json:"result,omitempty"`
	CostUSD      float64    `json:"cost_usd"`
	Usage        Usage      `json:"usage"`
	Turns        int        `json:"turns,omitempty"`       // the agent's turns, as it reported them
	AgentModel   string     `json:"agent_model,omitempty"` // the model that did most of the work
	Hop          int        `json:"hop,omitempty"`         // agent-to-agent exchanges that led to it; 0 for people
	CreatedAt    time.Time  `json:"created_at"`
	StartedAt    *time.Time `json:"started_at,omitempty"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
	// Files attached to the prompt. Prompt and Prompts fill them in,
	// without their data.
	Attachments []Attachment `json:"attachments,omitempty"`
}

// Usage counts the tokens a prompt's turn used.
type Usage struct {
	Input      int64 `json:"input_tokens"` // uncached
	Output     int64 `json:"output_tokens"`
	CacheRead  int64 `json:"cache_read_tokens"`
	CacheWrite int64 `json:"cache_write_tokens"`
}

func (u *Usage) Add(v Usage) {
	u.Input, u.Output, u.CacheRead, u.CacheWrite = u.Input+v.Input, u.Output+v.Output, u.CacheRead+v.CacheRead, u.CacheWrite+v.CacheWrite
}

const promptCols = `id, session_id, content, model, effort, author_name, author_email, account_id, source,
	COALESCE(automation_id,''), COALESCE(dedup_key,''), status, error, result, cost_usd, input_tokens, output_tokens,
	cache_read_tokens, cache_write_tokens, turns, agent_model, hop, created_at, started_at, finished_at`

func scanPrompt(row scanner) (Prompt, error) {
	var p Prompt
	var created int64
	var started, finished sql.NullInt64
	err := row.Scan(&p.ID, &p.SessionID, &p.Content, &p.Model, &p.Effort, &p.Author.Name, &p.Author.Email, &p.AccountID, &p.Source,
		&p.AutomationID, &p.DedupKey, &p.Status, &p.Error, &p.Result, &p.CostUSD, &p.Usage.Input, &p.Usage.Output,
		&p.Usage.CacheRead, &p.Usage.CacheWrite, &p.Turns, &p.AgentModel, &p.Hop, &created, &started, &finished)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	p.CreatedAt = fromMS(created)
	p.StartedAt, p.FinishedAt = optMS(started), optMS(finished)
	return p, err
}

// CreatePrompt queues p with its attachments. If p.DedupKey matches an
// existing prompt, p is replaced by that prompt and created is false.
func (s *Store) CreatePrompt(ctx context.Context, p *Prompt) (created bool, err error) {
	p.Status, p.CreatedAt = Queued, time.Now()
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO prompts (id, session_id, content, model, effort, author_name,
		author_email, account_id, source, automation_id, dedup_key, status, hop, created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(dedup_key) DO NOTHING`,
		p.ID, p.SessionID, p.Content, p.Model, p.Effort, p.Author.Name, p.Author.Email, p.AccountID, p.Source,
		null(p.AutomationID), null(p.DedupKey), p.Status, p.Hop, ms(p.CreatedAt))
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if *p, err = scanPrompt(tx.QueryRowContext(ctx, `SELECT `+promptCols+` FROM prompts WHERE dedup_key=?`,
			p.DedupKey)); err != nil {
			return false, err
		}
		files, err := promptAttachments(ctx, tx, `prompt_id=?`, p.ID)
		p.Attachments = files[p.ID]
		return false, err
	}
	if err := addAttachments(ctx, tx, p); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func (s *Store) Prompt(ctx context.Context, id string) (Prompt, error) {
	p, err := scanPrompt(s.r.QueryRowContext(ctx, `SELECT `+promptCols+` FROM prompts WHERE id=?`, id))
	if err != nil {
		return p, err
	}
	files, err := promptAttachments(ctx, s.r, `prompt_id=?`, id)
	p.Attachments = files[id]
	return p, err
}

func (s *Store) PromptByDedupKey(ctx context.Context, key string) (Prompt, error) {
	return scanPrompt(s.r.QueryRowContext(ctx, `SELECT `+promptCols+` FROM prompts WHERE dedup_key=?`, key))
}

func (s *Store) Prompts(ctx context.Context, sessionID string) ([]Prompt, error) {
	ps, err := query(ctx, s.r, scanPrompt, `SELECT `+promptCols+` FROM prompts WHERE session_id=?
		ORDER BY created_at, rowid`, sessionID)
	if err != nil {
		return nil, err
	}
	files, err := promptAttachments(ctx, s.r, `session_id=?`, sessionID)
	for i := range ps {
		ps[i].Attachments = files[ps[i].ID]
	}
	return ps, err
}

// ClaimNext marks the oldest queued prompt of a session running and returns it.
func (s *Store) ClaimNext(ctx context.Context, sessionID string) (Prompt, error) {
	return scanPrompt(s.w.QueryRowContext(ctx, `UPDATE prompts SET status='running', started_at=?
		WHERE id = (SELECT id FROM prompts WHERE session_id=? AND status='queued' ORDER BY created_at, rowid LIMIT 1)
		RETURNING `+promptCols, ms(time.Now()), sessionID))
}

func (s *Store) FinishPrompt(ctx context.Context, p *Prompt) error {
	now := time.Now()
	p.FinishedAt = &now
	_, err := s.w.ExecContext(ctx, `UPDATE prompts SET status=?, error=?, result=?, cost_usd=?, input_tokens=?,
		output_tokens=?, cache_read_tokens=?, cache_write_tokens=?, turns=?, agent_model=?, finished_at=? WHERE id=?`,
		p.Status, p.Error, p.Result, p.CostUSD, p.Usage.Input, p.Usage.Output, p.Usage.CacheRead, p.Usage.CacheWrite,
		p.Turns, p.AgentModel, ms(now), p.ID)
	return err
}

// CancelQueued cancels one queued prompt, or every queued prompt of the
// session when promptID is empty, and returns what it cancelled.
func (s *Store) CancelQueued(ctx context.Context, sessionID, promptID string) ([]Prompt, error) {
	return query(ctx, s.w, scanPrompt, `UPDATE prompts SET status='cancelled', finished_at=?
		WHERE session_id=? AND status='queued' AND (?='' OR id=?) RETURNING `+promptCols,
		ms(time.Now()), sessionID, promptID, promptID)
}

// RecoverRunning fails prompts left running by a previous process.
func (s *Store) RecoverRunning(ctx context.Context, reason string) ([]Prompt, error) {
	return query(ctx, s.w, scanPrompt, `UPDATE prompts SET status='failed', error=?, finished_at=?
		WHERE status='running' RETURNING `+promptCols, reason, ms(time.Now()))
}

// QueuedSessions lists sessions with prompts waiting to run.
func (s *Store) QueuedSessions(ctx context.Context) ([]string, error) {
	return query(ctx, s.r, func(r scanner) (id string, err error) { return id, r.Scan(&id) }, `SELECT DISTINCT session_id FROM prompts WHERE status='queued'`)
}

func (s *Store) AutomationRuns(ctx context.Context, automationID string, limit int) ([]Prompt, error) {
	return query(ctx, s.r, scanPrompt, `SELECT `+promptCols+` FROM prompts WHERE automation_id=?
		ORDER BY created_at DESC LIMIT ?`, automationID, limit)
}

func (s *Store) AutomationBusy(ctx context.Context, automationID string) (bool, error) {
	var n int
	err := s.r.QueryRowContext(ctx, `SELECT COUNT(*) FROM prompts WHERE automation_id=? AND status IN ('queued','running')`,
		automationID).Scan(&n)
	return n > 0, err
}

// ------------------------------------------------------------------ events

type Event struct {
	Session string          `json:"session"`
	Seq     int64           `json:"seq,omitempty"` // 0 = ephemeral, never stored
	Type    string          `json:"type"`
	Prompt  string          `json:"prompt,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
	At      time.Time       `json:"at"`
}

// AppendEvent stores e and assigns its sequence number.
func (s *Store) AppendEvent(ctx context.Context, e *Event) error {
	return s.w.QueryRowContext(ctx, `INSERT INTO events (session_id, seq, type, prompt_id, data, at)
		VALUES (?, (SELECT COALESCE(MAX(seq),0)+1 FROM events WHERE session_id=?), ?, ?, ?, ?) RETURNING seq`,
		e.Session, e.Session, e.Type, e.Prompt, string(e.Data), ms(e.At)).Scan(&e.Seq)
}

func (s *Store) Events(ctx context.Context, sessionID string, after int64, limit int) ([]Event, error) {
	return query(ctx, s.r, func(r scanner) (e Event, err error) {
		var data string
		var at int64
		err = r.Scan(&e.Session, &e.Seq, &e.Type, &e.Prompt, &data, &at)
		e.Data, e.At = json.RawMessage(data), fromMS(at)
		return e, err
	}, `SELECT session_id, seq, type, prompt_id, data, at FROM events
		WHERE session_id=? AND seq>? ORDER BY seq LIMIT ?`, sessionID, after, limit)
}

// EventsOfType returns a session's stored events of the given types, oldest
// first.
func (s *Store) EventsOfType(ctx context.Context, sessionID string, types ...string) ([]Event, error) {
	if len(types) == 0 {
		return nil, nil
	}
	args := []any{sessionID}
	for _, t := range types {
		args = append(args, t)
	}
	return query(ctx, s.r, func(r scanner) (e Event, err error) {
		var data string
		var at int64
		err = r.Scan(&e.Session, &e.Seq, &e.Type, &e.Prompt, &data, &at)
		e.Data, e.At = json.RawMessage(data), fromMS(at)
		return e, err
	}, `SELECT session_id, seq, type, prompt_id, data, at FROM events
		WHERE session_id=? AND type IN (?`+strings.Repeat(",?", len(types)-1)+`) ORDER BY seq`, args...)
}

// ------------------------------------------------------------- automations

type Automation struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Repos         []RepoRef  `json:"repos"`
	EnvironmentID string     `json:"environment_id,omitempty"`
	Prompt        string     `json:"prompt"`
	Model         string     `json:"model"`
	Effort        string     `json:"effort"`
	Schedule      string     `json:"schedule"`
	TeamID        string     `json:"team_id,omitempty"`    // the owning team; "" = the workspace
	AccountID     string     `json:"account_id,omitempty"` // who it runs as: whoever made it
	Reuse         bool       `json:"reuse"`
	Enabled       bool       `json:"enabled"`
	Failures      int        `json:"failures"`
	NextRunAt     *time.Time `json:"next_run_at,omitempty"`
	HookHash      string     `json:"-"`
	CreatedAt     time.Time  `json:"created_at"`

	// Trigger, when set, fires the automation on matching events from a
	// git host. Its conditions are stored as JSON.
	TriggerEvent      string          `json:"trigger_event"`
	TriggerConditions json.RawMessage `json:"trigger_conditions"`
}

const automationCols = `id, name, repos, environment_id, prompt, model, effort, schedule, reuse, enabled,
	failures, next_run_at, hook_hash, created_at, owner_team_id, account_id, trigger_event, trigger_conditions`

func scanAutomation(row scanner) (Automation, error) {
	var a Automation
	var repos string
	var next sql.NullInt64
	var created int64
	var conds string
	err := row.Scan(&a.ID, &a.Name, &repos, &a.EnvironmentID, &a.Prompt, &a.Model, &a.Effort, &a.Schedule,
		&a.Reuse, &a.Enabled, &a.Failures, &next, &a.HookHash, &created, &a.TeamID, &a.AccountID, &a.TriggerEvent, &conds)
	a.TriggerConditions = json.RawMessage(conds)
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	a.Repos = decodeRepos(repos)
	a.NextRunAt, a.CreatedAt = optMS(next), fromMS(created)
	return a, err
}

func (s *Store) CreateAutomation(ctx context.Context, a *Automation) error {
	a.CreatedAt = time.Now()
	_, err := s.w.ExecContext(ctx, `INSERT INTO automations (`+automationCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		a.ID, a.Name, encodeRepos(a.Repos), a.EnvironmentID, a.Prompt, a.Model, a.Effort, a.Schedule, a.Reuse,
		a.Enabled, a.Failures, optToMS(a.NextRunAt), a.HookHash, ms(a.CreatedAt), a.TeamID, a.AccountID,
		a.TriggerEvent, conditionsJSON(a.TriggerConditions))
	return err
}

func (s *Store) SaveAutomation(ctx context.Context, a *Automation) error {
	_, err := s.w.ExecContext(ctx, `UPDATE automations SET name=?, repos=?, environment_id=?, prompt=?, model=?,
		effort=?, schedule=?, reuse=?, enabled=?, failures=?, next_run_at=?, trigger_event=?, trigger_conditions=? WHERE id=?`,
		a.Name, encodeRepos(a.Repos), a.EnvironmentID, a.Prompt, a.Model, a.Effort, a.Schedule, a.Reuse,
		a.Enabled, a.Failures, optToMS(a.NextRunAt), a.TriggerEvent, conditionsJSON(a.TriggerConditions), a.ID)
	return err
}

func (s *Store) Automation(ctx context.Context, id string) (Automation, error) {
	return scanAutomation(s.r.QueryRowContext(ctx, `SELECT `+automationCols+` FROM automations WHERE id=?`, id))
}

func (s *Store) Automations(ctx context.Context) ([]Automation, error) {
	return query(ctx, s.r, scanAutomation, `SELECT `+automationCols+` FROM automations ORDER BY created_at DESC`)
}

// RecordAutomationRun counts a finished run: a success clears the count of
// failures in a row, a failure adds one and pauses the automation at max.
// It reports whether this run paused it.
func (s *Store) RecordAutomationRun(ctx context.Context, id string, ok bool, max int) (paused bool, err error) {
	if ok {
		_, err := s.w.ExecContext(ctx, `UPDATE automations SET failures=0 WHERE id=?`, id)
		return false, err
	}
	var failures int
	err = s.w.QueryRowContext(ctx, `UPDATE automations SET failures=failures+1,
		enabled = CASE WHEN failures+1 >= ? THEN 0 ELSE enabled END WHERE id=? RETURNING failures`, max, id).Scan(&failures)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return failures == max, err // the run that reached max paused it; later ones find it paused
}

// SetAutomationHookHash replaces an automation's webhook token.
func (s *Store) SetAutomationHookHash(ctx context.Context, id, hash string) error {
	res, err := s.w.ExecContext(ctx, `UPDATE automations SET hook_hash=? WHERE id=?`, hash, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteAutomation(ctx context.Context, id string) error {
	_, err := s.w.ExecContext(ctx, `DELETE FROM automations WHERE id=?`, id)
	return err
}

// TriggeredAutomations lists the enabled automations that fire on events of
// kind.
func (s *Store) TriggeredAutomations(ctx context.Context, kind string) ([]Automation, error) {
	return query(ctx, s.r, scanAutomation, `SELECT `+automationCols+` FROM automations
		WHERE enabled=1 AND trigger_event=? ORDER BY created_at`, kind)
}

func conditionsJSON(c json.RawMessage) string {
	if len(c) == 0 || string(c) == "null" {
		return "[]"
	}
	return string(c)
}

func (s *Store) DueAutomations(ctx context.Context, now time.Time) ([]Automation, error) {
	return query(ctx, s.r, scanAutomation, `SELECT `+automationCols+` FROM automations
		WHERE enabled=1 AND schedule!='' AND next_run_at<=?`, ms(now))
}

// AdvanceSchedule moves next_run_at from prev to next. It reports false if
// another tick already advanced it, so each due time fires once.
func (s *Store) AdvanceSchedule(ctx context.Context, id string, prev, next time.Time) (bool, error) {
	res, err := s.w.ExecContext(ctx, `UPDATE automations SET next_run_at=? WHERE id=? AND next_run_at=?`,
		ms(next), id, ms(prev))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// ------------------------------------------------------------------ helpers

type scanner interface{ Scan(...any) error }

// queryer is a database or a transaction.
type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// query runs q on db and scans every row with scan.
func query[T any](ctx context.Context, db queryer, scan func(scanner) (T, error), q string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// placeholders is n comma-separated SQL parameters.
func placeholders(n int) string {
	if n == 0 {
		return "NULL" // IN (NULL) matches nothing
	}
	return "?" + strings.Repeat(",?", n-1)
}

func null(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func ms(t time.Time) int64     { return t.UnixMilli() }
func fromMS(v int64) time.Time { return time.UnixMilli(v) }
func optToMS(t *time.Time) any {
	if t == nil {
		return nil
	}
	return ms(*t)
}
func optMS(v sql.NullInt64) *time.Time {
	if !v.Valid {
		return nil
	}
	t := fromMS(v.Int64)
	return &t
}
