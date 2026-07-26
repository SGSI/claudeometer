package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestUpsertUsage_RoundTripsWeeklyReset(t *testing.T) {
	s := newTestStore(t)
	if err := s.CreateUser(&User{
		UserID: "user-1", DisplayName: "Alice", SigningPubKey: "sign",
		EncryptionPubKey: "enc", DeviceID: "dev-1", CreatedAt: 1000, LastSeen: 1000,
	}); err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}

	fiveReset := int64(1_893_456_000)
	weekReset := int64(1_893_800_000)
	usage := Usage{
		FiveHourPct: 62, SevenDayPct: 20,
		ResetAt: &fiveReset, SevenDayResetAt: &weekReset,
		AvailableToLend: true,
	}
	if err := s.UpsertUsage("user-1", usage, 2000); err != nil {
		t.Fatalf("UpsertUsage() error = %v", err)
	}

	board, err := s.ListBoard()
	if err != nil {
		t.Fatalf("ListBoard() error = %v", err)
	}
	if len(board) != 1 {
		t.Fatalf("board len = %d, want 1", len(board))
	}
	if board[0].SevenDayResetAt == nil {
		t.Fatal("SevenDayResetAt = nil, want the posted weekly reset")
	}
	if got := *board[0].SevenDayResetAt; got != weekReset {
		t.Fatalf("SevenDayResetAt = %d, want %d", got, weekReset)
	}
	// The two windows must not be confused for one another.
	if got := *board[0].ResetAt; got != fiveReset {
		t.Fatalf("ResetAt = %d, want %d", got, fiveReset)
	}
}

// A client that predates the field sends no weekly reset. That must persist as
// NULL and read back as nil — "unknown", not a zero timestamp, which the UI would
// render as a rollover in 1970.
func TestUpsertUsage_AbsentWeeklyResetStaysNull(t *testing.T) {
	s := newTestStore(t)
	if err := s.CreateUser(&User{
		UserID: "user-1", DisplayName: "Alice", SigningPubKey: "sign",
		EncryptionPubKey: "enc", DeviceID: "dev-1", CreatedAt: 1000, LastSeen: 1000,
	}); err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}
	fiveReset := int64(1_893_456_000)
	usage := Usage{FiveHourPct: 62, SevenDayPct: 20, ResetAt: &fiveReset, AvailableToLend: true}
	if err := s.UpsertUsage("user-1", usage, 2000); err != nil {
		t.Fatalf("UpsertUsage() error = %v", err)
	}

	board, err := s.ListBoard()
	if err != nil {
		t.Fatalf("ListBoard() error = %v", err)
	}
	if board[0].SevenDayResetAt != nil {
		t.Fatalf("SevenDayResetAt = %v, want nil", *board[0].SevenDayResetAt)
	}
}

// Re-posting without a weekly reset must clear a previously-stored one, rather
// than leaving a stale rollover time on the row forever.
func TestUpsertUsage_WeeklyResetCanBeCleared(t *testing.T) {
	s := newTestStore(t)
	if err := s.CreateUser(&User{
		UserID: "user-1", DisplayName: "Alice", SigningPubKey: "sign",
		EncryptionPubKey: "enc", DeviceID: "dev-1", CreatedAt: 1000, LastSeen: 1000,
	}); err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}
	weekReset := int64(1_893_800_000)
	if err := s.UpsertUsage("user-1", Usage{SevenDayResetAt: &weekReset}, 2000); err != nil {
		t.Fatalf("UpsertUsage() first error = %v", err)
	}
	if err := s.UpsertUsage("user-1", Usage{}, 3000); err != nil {
		t.Fatalf("UpsertUsage() second error = %v", err)
	}

	board, err := s.ListBoard()
	if err != nil {
		t.Fatalf("ListBoard() error = %v", err)
	}
	if board[0].SevenDayResetAt != nil {
		t.Fatalf("SevenDayResetAt = %v, want nil after clearing", *board[0].SevenDayResetAt)
	}
}

// The live relay's database was created before seven_day_reset_at existed, and
// `CREATE TABLE IF NOT EXISTS` will not add a column to an existing table. This
// builds that exact pre-migration shape by hand, then opens it through Open() to
// prove the ALTER runs, existing rows survive, and the column is usable.
func TestOpen_MigratesPreExistingUsagePostsTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")

	legacy, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("open legacy db: %v", err)
	}
	_, err = legacy.Exec(`
		CREATE TABLE users (
		  user_id TEXT PRIMARY KEY, display_name TEXT NOT NULL,
		  signing_pubkey TEXT NOT NULL, encryption_pubkey TEXT,
		  device_id TEXT NOT NULL, created_at INTEGER NOT NULL, last_seen INTEGER NOT NULL
		);
		CREATE TABLE usage_posts (
		  user_id TEXT PRIMARY KEY REFERENCES users(user_id),
		  five_hour_pct REAL NOT NULL, seven_day_pct REAL NOT NULL,
		  reset_at INTEGER, available_to_lend INTEGER NOT NULL, posted_at INTEGER NOT NULL
		);
		INSERT INTO users VALUES ('user-1','Alice','sign','enc','dev-1',1000,1000);
		INSERT INTO usage_posts VALUES ('user-1', 62, 20, 1893456000, 1, 2000);
	`)
	if err != nil {
		t.Fatalf("seed legacy schema: %v", err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatalf("close legacy db: %v", err)
	}

	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open() on legacy db error = %v", err)
	}
	defer s.Close() //nolint:errcheck // test cleanup

	// Opening twice must be safe — the migration runs on every Open.
	if hasCol, err := columnExists(s.db, "usage_posts", "seven_day_reset_at"); err != nil || !hasCol {
		t.Fatalf("column missing after migration: %v %v", hasCol, err)
	}

	board, err := s.ListBoard()
	if err != nil {
		t.Fatalf("ListBoard() after migration error = %v", err)
	}
	if len(board) != 1 {
		t.Fatalf("board len = %d, want the pre-existing row preserved", len(board))
	}
	if board[0].SevenDayResetAt != nil {
		t.Fatalf("migrated row SevenDayResetAt = %v, want nil", *board[0].SevenDayResetAt)
	}
	if board[0].FiveHourPct == nil || *board[0].FiveHourPct != 62 {
		t.Fatalf("pre-existing usage lost: %+v", board[0])
	}

	// And the new column is writable on the migrated table.
	weekReset := int64(1_893_800_000)
	if err := s.UpsertUsage("user-1", Usage{SevenDayResetAt: &weekReset}, 4000); err != nil {
		t.Fatalf("UpsertUsage() after migration error = %v", err)
	}
	board, err = s.ListBoard()
	if err != nil {
		t.Fatalf("ListBoard() error = %v", err)
	}
	if board[0].SevenDayResetAt == nil || *board[0].SevenDayResetAt != weekReset {
		t.Fatalf("weekly reset not stored after migration: %+v", board[0])
	}
}
