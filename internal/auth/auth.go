package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	hashIterations       = 120000
	saltBytes            = 16
	keyBytes             = 32
	sessionTouchInterval = 5 * time.Minute
	// SessionTTL is how long a session lives without being used. Every use
	// pushes the expiry out again, so a device in regular use never has to
	// sign in twice.
	SessionTTL = 30 * 24 * time.Hour
)

var (
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrForbidden          = errors.New("forbidden")
	ErrSetupComplete      = errors.New("initial setup is already complete")
)

type Store struct {
	db *sql.DB
}

type User struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	IsAdmin     bool   `json:"isAdmin"`
	Disabled    bool   `json:"disabled,omitempty"`
	CreatedAt   string `json:"createdAt,omitempty"`
	// Avatar is an opaque version string ("" = no avatar); clients append it
	// as ?v= so a replaced image busts immutable caches.
	Avatar string `json:"avatar,omitempty"`
	// RestrictLibraries limits a non-admin user to AllowedLibraries when true.
	RestrictLibraries bool     `json:"restrictLibraries,omitempty"`
	AllowedLibraries  []string `json:"allowedLibraries,omitempty"`
	// MetadataLanguage is the user's preferred BCP-47 language tag (e.g. "de-DE", "en-US")
	// for remote synopses and search metadata across all clients.
	MetadataLanguage string `json:"metadataLanguage,omitempty"`
}

// CanAccessLibrary reports whether the user may view or play content from libraryID.
// Admins and unrestricted users can access all libraries.
func (u User) CanAccessLibrary(libraryID string) bool {
	if u.IsAdmin || !u.RestrictLibraries {
		return true
	}
	for _, id := range u.AllowedLibraries {
		if id == libraryID {
			return true
		}
	}
	return false
}

type CreateUserInput struct {
	Username          string
	DisplayName       string
	Password          string
	IsAdmin           bool
	RestrictLibraries bool
	AllowedLibraries  []string
}

type UpdateUserInput struct {
	DisplayName       *string
	Password          string
	IsAdmin           *bool
	Disabled          *bool
	RestrictLibraries *bool
	AllowedLibraries  *[]string
}

func NewStore(db *sql.DB) *Store {
	return &Store{db: db}
}

func (s *Store) UserCount(ctx context.Context) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

// BootstrapAdmin atomically creates the very first admin account when the
// database has no users yet. Returns ErrSetupComplete if any user already exists.
func (s *Store) BootstrapAdmin(ctx context.Context, username, displayName, password string) (User, error) {
	username = normalizeUsername(username)
	if username == "" || len(username) > 80 {
		return User{}, fmt.Errorf("invalid username")
	}
	if len(password) < 6 {
		return User{}, fmt.Errorf("password must be at least 6 characters")
	}
	displayName = strings.TrimSpace(displayName)
	if displayName == "" {
		displayName = username
	}
	hash, err := hashPassword(password)
	if err != nil {
		return User{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return User{}, err
	}
	if count > 0 {
		return User{}, ErrSetupComplete
	}
	res, err := tx.ExecContext(ctx, `
INSERT INTO users(username, display_name, password_hash, is_admin, restrict_libraries)
VALUES (?, ?, ?, 1, 0)`, username, displayName, hash)
	if err != nil {
		return User{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, err
	}
	return s.User(ctx, id)
}

func (s *Store) EnsureBootstrap(ctx context.Context, username, password string) (bool, User, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return false, User{}, err
	}
	if count > 0 {
		return false, User{}, nil
	}
	user, err := s.CreateUser(ctx, CreateUserInput{
		Username:    username,
		DisplayName: username,
		Password:    password,
		IsAdmin:     true,
	})
	return err == nil, user, err
}

func (s *Store) CreateUser(ctx context.Context, in CreateUserInput) (User, error) {
	username := normalizeUsername(in.Username)
	if username == "" || len(username) > 80 {
		return User{}, fmt.Errorf("invalid username")
	}
	if len(in.Password) < 6 {
		return User{}, fmt.Errorf("password must be at least 6 characters")
	}
	displayName := strings.TrimSpace(in.DisplayName)
	if displayName == "" {
		displayName = username
	}
	hash, err := hashPassword(in.Password)
	if err != nil {
		return User{}, err
	}
	restrictLibs := in.RestrictLibraries && !in.IsAdmin
	res, err := s.db.ExecContext(ctx, `
INSERT INTO users(username, display_name, password_hash, is_admin, restrict_libraries)
VALUES (?, ?, ?, ?, ?)`, username, displayName, hash, boolInt(in.IsAdmin), boolInt(restrictLibs))
	if err != nil {
		return User{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return User{}, err
	}
	if restrictLibs {
		if err := s.replaceUserLibraries(ctx, id, in.AllowedLibraries); err != nil {
			return User{}, err
		}
	}
	return s.User(ctx, id)
}

func (s *Store) Users(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, username, display_name, is_admin, disabled, created_at, avatar, restrict_libraries, COALESCE(metadata_language, '') FROM users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var users []User
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	allLibs, err := s.loadAllUserLibraries(ctx)
	if err != nil {
		return nil, err
	}
	for i := range users {
		if users[i].RestrictLibraries {
			users[i].AllowedLibraries = allLibs[users[i].ID]
			if users[i].AllowedLibraries == nil {
				users[i].AllowedLibraries = []string{}
			}
		}
	}
	return users, nil
}

func (s *Store) User(ctx context.Context, id int64) (User, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, username, display_name, is_admin, disabled, created_at, avatar, restrict_libraries, COALESCE(metadata_language, '') FROM users WHERE id = ?`, id)
	user, err := scanUser(row)
	if err != nil {
		return User{}, err
	}
	if user.RestrictLibraries {
		libs, err := s.loadUserLibraries(ctx, user.ID)
		if err != nil {
			return User{}, err
		}
		user.AllowedLibraries = libs
	}
	return user, nil
}

func (s *Store) UpdateUser(ctx context.Context, id int64, in UpdateUserInput) (User, error) {
	user, err := s.User(ctx, id)
	if err != nil {
		return User{}, err
	}
	displayName := user.DisplayName
	isAdmin := user.IsAdmin
	disabled := user.Disabled
	restrictLibs := user.RestrictLibraries
	if in.DisplayName != nil {
		displayName = strings.TrimSpace(*in.DisplayName)
		if displayName == "" {
			displayName = user.Username
		}
	}
	if in.IsAdmin != nil {
		isAdmin = *in.IsAdmin
	}
	if in.Disabled != nil {
		disabled = *in.Disabled
	}
	if in.RestrictLibraries != nil {
		restrictLibs = *in.RestrictLibraries
	}
	if isAdmin {
		restrictLibs = false
	}
	if in.Password != "" && len(in.Password) < 6 {
		return User{}, fmt.Errorf("password must be at least 6 characters")
	}
	if in.Password != "" {
		hash, err := hashPassword(in.Password)
		if err != nil {
			return User{}, err
		}
		_, err = s.db.ExecContext(ctx, `
UPDATE users
SET display_name = ?, password_hash = ?, is_admin = ?, disabled = ?, restrict_libraries = ?, updated_at = CURRENT_TIMESTAMP
WHERE id = ?`, displayName, hash, boolInt(isAdmin), boolInt(disabled), boolInt(restrictLibs), id)
		if err != nil {
			return User{}, err
		}
	} else {
		_, err = s.db.ExecContext(ctx, `
UPDATE users
SET display_name = ?, is_admin = ?, disabled = ?, restrict_libraries = ?, updated_at = CURRENT_TIMESTAMP
WHERE id = ?`, displayName, boolInt(isAdmin), boolInt(disabled), boolInt(restrictLibs), id)
		if err != nil {
			return User{}, err
		}
	}
	if !restrictLibs {
		if err := s.replaceUserLibraries(ctx, id, nil); err != nil {
			return User{}, err
		}
	} else if in.AllowedLibraries != nil {
		if err := s.replaceUserLibraries(ctx, id, *in.AllowedLibraries); err != nil {
			return User{}, err
		}
	}
	return s.User(ctx, id)
}

func (s *Store) SetAvatar(ctx context.Context, id int64, version string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users SET avatar = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, version, id)
	return err
}

func (s *Store) SetMetadataLanguage(ctx context.Context, id int64, lang string) error {
	lang = NormalizeMetadataLanguage(lang)
	_, err := s.db.ExecContext(ctx, `UPDATE users SET metadata_language = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, lang, id)
	return err
}

// NormalizeMetadataLanguage validates and normalizes a BCP-47 tag like "de-DE" or "en-US".
// Empty string means default (auto / en-US).
func NormalizeMetadataLanguage(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || strings.EqualFold(s, "auto") || strings.EqualFold(s, "default") {
		return ""
	}
	s = strings.ReplaceAll(s, "_", "-")
	parts := strings.Split(s, "-")
	if len(parts) == 1 && len(parts[0]) == 2 {
		switch strings.ToLower(parts[0]) {
		case "de":
			return "de-DE"
		case "en":
			return "en-US"
		case "fr":
			return "fr-FR"
		case "es":
			return "es-ES"
		case "it":
			return "it-IT"
		case "pt":
			return "pt-BR"
		case "nl":
			return "nl-NL"
		case "pl":
			return "pl-PL"
		case "ja":
			return "ja-JP"
		case "ko":
			return "ko-KR"
		case "tr":
			return "tr-TR"
		default:
			return strings.ToLower(parts[0])
		}
	}
	if len(parts) == 2 && len(parts[0]) == 2 && len(parts[1]) == 2 {
		return strings.ToLower(parts[0]) + "-" + strings.ToUpper(parts[1])
	}
	if len(s) > 16 {
		return ""
	}
	return s
}

func (s *Store) EnabledAdminCount(ctx context.Context) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE is_admin = 1 AND disabled = 0`).Scan(&count)
	return count, err
}

func (s *Store) Authenticate(ctx context.Context, username, password string) (User, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, username, display_name, password_hash, is_admin, disabled, created_at, avatar, restrict_libraries, COALESCE(metadata_language, '')
FROM users WHERE username = ?`, normalizeUsername(username))
	var user User
	var hash string
	var isAdmin, disabled, restrictLibs int
	if err := row.Scan(&user.ID, &user.Username, &user.DisplayName, &hash, &isAdmin, &disabled, &user.CreatedAt, &user.Avatar, &restrictLibs, &user.MetadataLanguage); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, ErrInvalidCredentials
		}
		return User{}, err
	}
	if disabled != 0 {
		return User{}, ErrForbidden
	}
	if !checkPassword(password, hash) {
		return User{}, ErrInvalidCredentials
	}
	user.IsAdmin = isAdmin != 0
	user.Disabled = false
	user.RestrictLibraries = restrictLibs != 0 && !user.IsAdmin
	if user.RestrictLibraries {
		libs, err := s.loadUserLibraries(ctx, user.ID)
		if err != nil {
			return User{}, err
		}
		user.AllowedLibraries = libs
	}
	return user, nil
}

func (s *Store) CreateSession(ctx context.Context, userID int64, ttl time.Duration) (string, error) {
	token, err := randomToken(32)
	if err != nil {
		return "", err
	}
	expires := time.Now().Add(ttl).UTC().Format(time.RFC3339)
	_, err = s.db.ExecContext(ctx, `
INSERT INTO auth_sessions(token, user_id, expires_at)
VALUES (?, ?, ?)`, token, userID, expires)
	return token, err
}

func (s *Store) UserByToken(ctx context.Context, token string) (User, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return User{}, sql.ErrNoRows
	}
	row := s.db.QueryRowContext(ctx, `
SELECT u.id, u.username, u.display_name, u.is_admin, u.disabled, u.created_at, u.avatar, u.restrict_libraries, COALESCE(u.metadata_language, ''), s.last_seen_at
FROM auth_sessions s
JOIN users u ON u.id = s.user_id
WHERE s.token = ? AND s.expires_at > ? AND u.disabled = 0`, token, time.Now().UTC().Format(time.RFC3339))
	var user User
	var isAdmin, disabled, restrictLibs int
	var lastSeen string
	if err := row.Scan(&user.ID, &user.Username, &user.DisplayName, &isAdmin, &disabled, &user.CreatedAt, &user.Avatar, &restrictLibs, &user.MetadataLanguage, &lastSeen); err != nil {
		return User{}, err
	}
	user.IsAdmin = isAdmin != 0
	user.Disabled = disabled != 0
	user.RestrictLibraries = restrictLibs != 0 && !user.IsAdmin
	if user.RestrictLibraries {
		libs, err := s.loadUserLibraries(ctx, user.ID)
		if err != nil {
			return User{}, err
		}
		user.AllowedLibraries = libs
	}
	if now := time.Now().UTC(); shouldTouchSession(lastSeen, now) {
		_, _ = s.db.ExecContext(ctx, `UPDATE auth_sessions SET last_seen_at = CURRENT_TIMESTAMP, expires_at = ? WHERE token = ?`,
			now.Add(SessionTTL).Format(time.RFC3339), token)
	}
	return user, nil
}

func shouldTouchSession(lastSeen string, now time.Time) bool {
	seenAt, err := parseSessionTime(lastSeen)
	if err != nil {
		return true
	}
	return now.Sub(seenAt) >= sessionTouchInterval
}

func parseSessionTime(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05"} {
		t, err := time.Parse(layout, value)
		if err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid session timestamp")
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM auth_sessions WHERE token = ?`, strings.TrimSpace(token))
	return err
}

func scanUser(row interface{ Scan(dest ...any) error }) (User, error) {
	var user User
	var isAdmin, disabled, restrictLibs int
	err := row.Scan(&user.ID, &user.Username, &user.DisplayName, &isAdmin, &disabled, &user.CreatedAt, &user.Avatar, &restrictLibs, &user.MetadataLanguage)
	user.IsAdmin = isAdmin != 0
	user.Disabled = disabled != 0
	user.RestrictLibraries = restrictLibs != 0 && !user.IsAdmin
	return user, err
}

func (s *Store) loadUserLibraries(ctx context.Context, userID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT library_id FROM user_libraries WHERE user_id = ? ORDER BY library_id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	libs := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		libs = append(libs, id)
	}
	return libs, rows.Err()
}

func (s *Store) loadAllUserLibraries(ctx context.Context) (map[int64][]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT user_id, library_id FROM user_libraries ORDER BY user_id, library_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]string{}
	for rows.Next() {
		var userID int64
		var libID string
		if err := rows.Scan(&userID, &libID); err != nil {
			return nil, err
		}
		out[userID] = append(out[userID], libID)
	}
	return out, rows.Err()
}

func (s *Store) replaceUserLibraries(ctx context.Context, userID int64, libIDs []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_libraries WHERE user_id = ?`, userID); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, raw := range libIDs {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if _, err := tx.ExecContext(ctx, `INSERT INTO user_libraries(user_id, library_id) VALUES (?, ?)`, userID, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func hashPassword(password string) (string, error) {
	salt := make([]byte, saltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := pbkdf2SHA256([]byte(password), salt, hashIterations, keyBytes)
	return fmt.Sprintf("pbkdf2_sha256$%d$%s$%s",
		hashIterations,
		base64.RawURLEncoding.EncodeToString(salt),
		base64.RawURLEncoding.EncodeToString(key)), nil
}

func checkPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2_sha256" {
		return false
	}
	iterations, err := strconv.Atoi(parts[1])
	if err != nil || iterations <= 0 {
		return false
	}
	salt, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	want, err := base64.RawURLEncoding.DecodeString(parts[3])
	if err != nil {
		return false
	}
	got := pbkdf2SHA256([]byte(password), salt, iterations, len(want))
	return subtle.ConstantTimeCompare(got, want) == 1
}

func pbkdf2SHA256(password, salt []byte, iterations, keyLen int) []byte {
	hashLen := sha256.Size
	blocks := (keyLen + hashLen - 1) / hashLen
	out := make([]byte, 0, blocks*hashLen)
	var intBlock [4]byte
	for block := 1; block <= blocks; block++ {
		binary.BigEndian.PutUint32(intBlock[:], uint32(block))
		mac := hmac.New(sha256.New, password)
		mac.Write(salt)
		mac.Write(intBlock[:])
		u := mac.Sum(nil)
		t := append([]byte(nil), u...)
		for i := 1; i < iterations; i++ {
			mac = hmac.New(sha256.New, password)
			mac.Write(u)
			u = mac.Sum(nil)
			for j := range t {
				t[j] ^= u[j]
			}
		}
		out = append(out, t...)
	}
	return out[:keyLen]
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func normalizeUsername(v string) string {
	return strings.ToLower(strings.TrimSpace(v))
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
