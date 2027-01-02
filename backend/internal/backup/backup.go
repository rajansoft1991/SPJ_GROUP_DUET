// Package backup makes, lists and restores whole-database backups with PostgreSQL's own tools
// (pg_dump, pg_restore and psql), for the Database backup screen of super admins.
//
// A backup is a pg_dump custom-format file (.dump) in one folder. A restore replaces every
// table of the database with the backup's in a single transaction, so it either all comes back
// or nothing changes; a backup of the current data is taken first, just in case.
package backup

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
	_ "time/tzdata" // India time for file names, also where the OS has no time zone data
)

// Kinds of backup, told apart by the file name's start.
const (
	KindManual        = "manual"
	KindBeforeRestore = "beforeRestore"
	KindUploaded      = "uploaded"
	KindBeforeRelease = "beforeRelease" // written by the release command before migrations
	KindDaily         = "daily"         // written by deploy/backup.sh on the server
)

var prefixes = []struct{ prefix, kind string }{
	{"spj_group_duet-", KindManual},
	{"before-restore-", KindBeforeRestore},
	{"before-release-", KindBeforeRelease},
	{"uploaded-", KindUploaded},
	{"spj-", KindDaily},
}

// validName keeps every file name a plain name inside the backup folder.
var validName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,150}\.dump$`)

var india = func() *time.Location {
	if l, err := time.LoadLocation("Asia/Kolkata"); err == nil {
		return l
	}
	return time.FixedZone("IST", 5*3600+1800)
}()

type File struct {
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"createdAt"`
	Kind      string    `json:"kind"`
}

// Store runs the PostgreSQL tools against one database and keeps the backups in one folder.
type Store struct {
	dir   string
	pgBin string
	dbURL string // without the password
	pass  string
	now   func() time.Time
}

func NewStore(dir, pgBin, databaseURL string) (*Store, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	pass := ""
	if u.User != nil {
		pass, _ = u.User.Password()
		u.User = url.User(u.User.Username())
	}
	// The password goes to the tools in PGPASSWORD, never on their command line.
	return &Store{dir: abs, pgBin: pgBin, dbURL: u.String(), pass: pass}, nil
}

func (s *Store) Dir() string { return s.dir }

// tool finds pg_dump, pg_restore or psql: in PG_BIN when set, otherwise on PATH.
func (s *Store) tool(name string) (string, error) {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if s.pgBin != "" {
		p := filepath.Join(s.pgBin, name)
		if _, err := os.Stat(p); err != nil {
			return "", fmt.Errorf("%s was not found in PG_BIN (%s)", name, s.pgBin)
		}
		return p, nil
	}
	p, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("%s was not found; set PG_BIN in backend\\.env to the PostgreSQL bin folder", name)
	}
	return p, nil
}

// Check reports what stops backups from working, or nil when the tools are there.
func (s *Store) Check() error {
	for _, t := range []string{"pg_dump", "pg_restore", "psql"} {
		if _, err := s.tool(t); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) command(ctx context.Context, tool string, args ...string) (*exec.Cmd, error) {
	p, err := s.tool(tool)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, p, args...)
	cmd.Env = append(os.Environ(), "PGPASSWORD="+s.pass, "PGCONNECT_TIMEOUT=10")
	return cmd, nil
}

// run runs a tool and turns a failure into an error carrying the end of its message.
func run(cmd *exec.Cmd) error {
	var stderr tail
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return toolError(cmd, err, stderr.String())
	}
	return nil
}

func toolError(cmd *exec.Cmd, err error, stderr string) error {
	msg := strings.TrimSpace(stderr)
	if msg == "" {
		msg = err.Error()
	}
	return fmt.Errorf("%s: %s", filepath.Base(cmd.Path), msg)
}

// tail keeps the last 4 KB written to it: enough of a tool's error message.
type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > 4096 {
		t.b = t.b[len(t.b)-4096:]
	}
	return len(p), nil
}

func (t *tail) String() string { return string(t.b) }

func kindOf(name string) string {
	for _, p := range prefixes {
		if strings.HasPrefix(name, p.prefix) {
			return p.kind
		}
	}
	return KindUploaded
}

// List returns the backups, newest first.
func (s *Store) List() ([]File, error) {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return []File{}, nil
	}
	if err != nil {
		return nil, err
	}
	files := []File{}
	for _, e := range entries {
		if !e.Type().IsRegular() || !validName.MatchString(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		files = append(files, File{Name: e.Name(), Size: info.Size(), CreatedAt: info.ModTime(), Kind: kindOf(e.Name())})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].CreatedAt.After(files[j].CreatedAt) })
	return files, nil
}

// Path returns the full path of an existing backup, or os.ErrNotExist.
func (s *Store) Path(name string) (string, error) {
	if !validName.MatchString(name) {
		return "", os.ErrNotExist
	}
	p := filepath.Join(s.dir, name)
	info, err := os.Lstat(p)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", os.ErrNotExist
	}
	return p, nil
}

func (s *Store) newName(prefix string) string {
	now := s.now
	if now == nil {
		now = time.Now
	}
	stem := prefix + now().In(india).Format("2006-01-02_150405")
	// Keep the canonical F09 release filename for rollback tooling.
	if prefix != "before-release-" {
		stem += "-" + rand.Text()
	}
	return stem + ".dump"
}

// Claim a closed private file in the same directory. Never replace an existing dump.
func (s *Store) publish(part, name string) (File, error) {
	if !validName.MatchString(name) {
		return File{}, os.ErrInvalid
	}
	info, err := os.Lstat(part)
	if err != nil {
		return File{}, err
	}
	if !info.Mode().IsRegular() {
		return File{}, os.ErrInvalid
	}
	stem := strings.TrimSuffix(name, ".dump")
	for range 8 {
		if !validName.MatchString(name) {
			return File{}, os.ErrInvalid
		}
		err = publishExclusive(part, filepath.Join(s.dir, name))
		if err == nil {
			return File{Name: name, Size: info.Size(), CreatedAt: info.ModTime(), Kind: kindOf(name)}, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return File{}, err
		}
		name = stem + "-" + rand.Text() + ".dump"
	}
	return File{}, err
}

// Each writer owns a private temporary file on the destination volume.
// fill must close the file before returning. Never publish a partial dump.
func (s *Store) stage(prefix string, fill func(*os.File) error) (result File, err error) {
	if err := os.MkdirAll(s.dir, 0o750); err != nil {
		return File{}, err
	}
	f, err := os.CreateTemp(s.dir, ".backup-*.part")
	if err != nil {
		return File{}, err
	}
	part := f.Name()
	defer func() {
		// A successful Windows move already consumed our temporary name.
		if err != nil || runtime.GOOS != "windows" {
			os.Remove(part)
		}
	}()
	if err := fill(f); err != nil {
		return File{}, err
	}
	return s.publish(part, s.newName(prefix))
}

// Create writes a new backup of the whole database and returns it.
func (s *Store) Create(ctx context.Context, prefix string) (File, error) {
	return s.stage(prefix, func(f *os.File) error {
		if err := f.Close(); err != nil {
			return err
		}
		cmd, err := s.command(ctx, "pg_dump", "--format=custom", "--no-owner", "--file="+f.Name(), "--dbname="+s.dbURL)
		if err != nil {
			return err
		}
		return run(cmd)
	})
}

// Save keeps an uploaded file as a backup, after checking that pg_restore can read it.
func (s *Store) Save(ctx context.Context, original string, body io.Reader) (File, error) {
	if !strings.EqualFold(filepath.Ext(original), ".dump") {
		return File{}, ErrNotBackup
	}
	// Keep the client filename out of paths and audit references.
	return s.stage("uploaded-", func(f *os.File) error {
		var magic [5]byte
		_, err := io.ReadFull(body, magic[:])
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || (err == nil && string(magic[:]) != "PGDMP") {
			err = ErrNotBackup
		}
		if err == nil {
			_, err = f.Write(magic[:])
		}
		if err == nil {
			_, err = io.Copy(f, body)
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
		if err := s.Verify(ctx, f.Name()); err != nil {
			return ErrNotBackup
		}
		return nil
	})
}

// ErrNotBackup means a file is not a pg_dump custom-format backup.
var ErrNotBackup = errors.New("not a database backup")

// Verify checks that pg_restore can read a file's table of contents.
func (s *Store) Verify(ctx context.Context, path string) error {
	cmd, err := s.command(ctx, "pg_restore", "--list", path)
	if err != nil {
		return err
	}
	cmd.Stdout = io.Discard
	return run(cmd)
}

// Contents returns pg_restore's table of contents of a backup file, one entry a line. Duet D3
// (demo) uses it to check that a backup taken before a module is removed holds that module.
func (s *Store) Contents(ctx context.Context, path string) (string, error) {
	cmd, err := s.command(ctx, "pg_restore", "--list", path)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	cmd.Stdout = &out
	if err := run(cmd); err != nil {
		return "", err
	}
	return out.String(), nil
}

func (s *Store) Delete(name string) error {
	p, err := s.Path(name)
	if err != nil {
		return err
	}
	return os.Remove(p)
}

// restorePrefix empties the database inside the restore's transaction. The public schema is made
// again as PostgreSQL makes it, so tables added by migrations newer than the backup go too and
// those migrations simply run again afterwards.
const restorePrefix = `\set ON_ERROR_STOP on
SET client_min_messages = warning;
BEGIN;
DROP SCHEMA IF EXISTS public CASCADE;
CREATE SCHEMA public;
ALTER SCHEMA public OWNER TO pg_database_owner;
GRANT USAGE ON SCHEMA public TO PUBLIC;
`

// PendingTable is the SQL that makes the restore_pending table when the restored backup is older
// than migration 00043; the migration makes the same table.
const PendingTable = `CREATE TABLE IF NOT EXISTS public.restore_pending (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  backup      text NOT NULL,
  restored_at timestamptz NOT NULL DEFAULT now()
);`

// Restore replaces the whole database with a backup, in one transaction: pg_restore turns the
// backup into SQL and psql runs it after emptying the database. COMMIT is sent only once
// pg_restore has finished without error, so a broken backup changes nothing.
func (s *Store) Restore(ctx context.Context, name string) error { return s.restore(ctx, name, false) }

// RestorePending restores like Restore and, in the same transaction, records the restore in
// restore_pending, so the database is not served until a release has finished on it, even if the
// process stops between the commit and that release (R2-3, F11).
func (s *Store) RestorePending(ctx context.Context, name string) error {
	return s.restore(ctx, name, true)
}

func (s *Store) restore(ctx context.Context, name string, pending bool) error {
	p, err := s.Path(name)
	if err != nil {
		return err
	}
	if err := s.Verify(ctx, p); err != nil {
		return ErrNotBackup
	}
	args := []string{"--no-owner", "--file=-"}
	list, err := s.restoreList(ctx, p)
	if err != nil {
		return err
	}
	if list != "" {
		defer os.Remove(list)
		args = append(args, "--use-list="+list)
	}
	dump, err := s.command(ctx, "pg_restore", append(args, p)...)
	if err != nil {
		return err
	}
	apply, err := s.command(ctx, "psql", "--no-psqlrc", "--quiet", "--set=ON_ERROR_STOP=1", "--dbname="+s.dbURL)
	if err != nil {
		return err
	}
	out, err := dump.StdoutPipe()
	if err != nil {
		return err
	}
	var dumpErr, applyErr tail
	dump.Stderr = &dumpErr
	apply.Stderr = &applyErr
	apply.Stdout = io.Discard

	pr, pw := io.Pipe()
	apply.Stdin = pr
	if err := apply.Start(); err != nil {
		return err
	}
	if err := dump.Start(); err != nil {
		pw.CloseWithError(err)
		apply.Wait() //nolint:errcheck // the start error is what matters
		return err
	}
	feed := make(chan error, 1)
	go func() {
		_, err := io.WriteString(pw, restorePrefix)
		if err == nil {
			_, err = io.Copy(pw, out)
		}
		if err != nil {
			// psql stopped reading; pg_restore would wait forever to write the rest.
			dump.Process.Kill() //nolint:errcheck // it may have ended already
		}
		if werr := dump.Wait(); err == nil && werr != nil {
			err = toolError(dump, werr, dumpErr.String())
		}
		if err == nil && pending {
			// The name passed validName, so it holds no quote.
			_, err = io.WriteString(pw, "\n"+PendingTable+"\nINSERT INTO public.restore_pending (backup) VALUES ('"+name+"');\n")
		}
		if err == nil {
			_, err = io.WriteString(pw, "\nCOMMIT;\n")
		}
		if err != nil {
			// psql reaches the end of its input inside the open transaction and rolls it back.
			pw.CloseWithError(err)
		} else {
			pw.Close()
		}
		feed <- err
	}()
	aerr := apply.Wait()
	pr.Close() // unblock the feeder if psql stopped early
	ferr := <-feed
	if aerr != nil {
		return toolError(apply, aerr, applyErr.String())
	}
	return ferr
}

// restoreList returns a pg_restore list file for a restore by a login that is not a superuser,
// or "" for a superuser. Such a login (the maintenance login acting as the schema owner, F10)
// cannot set the default privileges of another role, which a backup from before the logins
// were separated holds for the login that ran the migrations then. Those entries are left out;
// the release that follows every restore sets the owner's default privileges again
// (internal/dbroles). Every other entry is kept as it is.
func (s *Store) restoreList(ctx context.Context, path string) (string, error) {
	who, err := s.command(ctx, "psql", "--no-psqlrc", "--quiet", "--no-align", "--tuples-only", "--dbname="+s.dbURL,
		"--command=SELECT current_user || ' ' || rolsuper FROM pg_roles WHERE rolname = current_user")
	if err != nil {
		return "", err
	}
	var whoErr tail
	who.Stderr = &whoErr
	b, err := who.Output()
	if err != nil {
		return "", toolError(who, err, whoErr.String())
	}
	role, super, _ := strings.Cut(strings.TrimSpace(string(b)), " ")
	if super != "false" {
		return "", nil
	}
	ls, err := s.command(ctx, "pg_restore", "--list", path)
	if err != nil {
		return "", err
	}
	var lsErr tail
	ls.Stderr = &lsErr
	toc, err := ls.Output()
	if err != nil {
		return "", toolError(ls, err, lsErr.String())
	}
	var keep strings.Builder
	for _, line := range strings.Split(string(toc), "\n") {
		if strings.Contains(line, " DEFAULT ACL ") && !strings.HasSuffix(strings.TrimSpace(line), " "+role) {
			keep.WriteString(";" + line + "\n") // a comment: pg_restore skips it
			continue
		}
		keep.WriteString(line + "\n")
	}
	f, err := os.CreateTemp("", "spj-restore-*.list")
	if err != nil {
		return "", err
	}
	if _, err := f.WriteString(keep.String()); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}
