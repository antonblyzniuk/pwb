// Package accounts: signing up and in, the profile, passwords, tokens and API keys.
package accounts

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"pwb/internal/cloud"
	"pwb/internal/core"
)

func Register(a *core.App) {
	a.SignIn = signIn
	registration := &core.Limit{Name: "registration", PerHour: 10}
	a.Handle(core.Route{Path: "token/", Post: login, Open: true, NoCredentials: true, Limit: &core.Limit{Name: "token", PerHour: 20}})
	a.Handle(core.Route{Path: "token/refresh/", Post: refresh, Open: true, NoCredentials: true, Limit: &core.Limit{}})
	a.Handle(core.Route{Path: "user/register/", Post: register, Open: true, Limit: registration})
	a.Handle(core.Route{Path: "admin/register/", Post: registerAdmin, Open: true, Limit: registration})
	a.Handle(core.Route{Path: "user/my-info/", Get: myInfo, Patch: updateInfo})
	a.Handle(core.Route{Path: "user/change-password/", Post: changePassword})
	a.Handle(core.Route{Path: "user/api-key/", Get: getKey, Post: newKey, Delete: deleteKey})
	a.Handle(core.Route{Path: "user/api-key/rotate/", Post: rotateKey})
}

const userColumns = `u.id, u.email, u.first_name, u.last_name, u.plan, u.password, u.profile_picture, u.is_staff, u.is_superuser, u.last_login, u.date_joined, u.is_active`

// scanUser reads userColumns and what the query has after them.
func scanUser(row pgx.Row, more ...any) (*core.User, error) {
	u := &core.User{}
	into := append([]any{&u.ID, &u.Email, &u.FirstName, &u.LastName, &u.Plan, &u.Password, &u.Picture, &u.IsStaff, &u.IsSuperuser, &u.LastLogin, &u.DateJoined, &u.Active}, more...)
	return u, row.Scan(into...)
}

// signIn reads the Authorization header, or X-Api-Key and X-Api-Secret.
func signIn(r *core.Request) error {
	parts := strings.Fields(r.Header.Get("Authorization"))
	if len(parts) == 0 || parts[0] != "Bearer" {
		key, secret := r.Header.Get("X-Api-Key"), r.Header.Get("X-Api-Secret")
		if key == "" && secret == "" {
			return nil
		}
		return byKey(r, key, secret)
	}
	fail := func(text, code string) error {
		return core.Unauthorized(core.Object{{Key: "detail", Value: text}, {Key: "code", Value: code}})
	}
	if len(parts) != 2 {
		return fail("Authorization header must contain two space-delimited values", "bad_authorization_header")
	}
	id, named, wrong := readToken(r.App.Cfg.SecretKey, parts[1], "access")
	if wrong != "" {
		return core.Unauthorized(core.Object{{Key: "detail", Value: "Given token not valid for any token type"}, {Key: "code", Value: "token_not_valid"},
			{Key: "messages", Value: []core.Object{{{Key: "token_class", Value: "AccessToken"}, {Key: "token_type", Value: "access"}, {Key: "message", Value: wrong}}}}})
	}
	if !named {
		return fail("Token contained no recognizable user identification", "token_not_valid")
	}
	user, err := ByID(r.Ctx(), r.App.DB, id)
	switch {
	case err != nil:
		return err
	case user == nil:
		return fail("User not found", "user_not_found")
	case !user.Active:
		return fail("User is inactive", "user_inactive")
	}
	r.User = user
	return nil
}

func validate(r *core.Request, partial bool, fields ...core.Field) (*core.Dict, error) {
	in, err := r.Input(core.TakesAll)
	if err != nil {
		return nil, err
	}
	d, wrong := core.Validate(fields, in, partial)
	if wrong != nil {
		return nil, core.Invalid(*wrong)
	}
	return d, nil
}

// --- tokens ------------------------------------------------------------------------------------------

// nobodysHash makes an unknown address take as long as a wrong password.
const nobodysHash = "pbkdf2_sha256$1200000$aaaaaaaaaaaaaaaaaaaaaa$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="

func login(r *core.Request) error {
	d, err := validate(r, false, core.Field{Name: "email", Required: true}, core.Field{Name: "password", Required: true})
	if err != nil {
		return err
	}
	user, err := Find(r.Ctx(), r.App.DB, d.Values["email"].(string), d.Values["password"].(string))
	if err != nil {
		return err
	}
	if user == nil {
		return core.Unauthorized(core.Detail("No active account found with the given credentials"))
	}
	return r.OK(newPair(r.App.Cfg.SecretKey, user.ID))
}

// ByID is one user, or nil.
func ByID(ctx context.Context, db *pgxpool.Pool, id int64) (*core.User, error) {
	user, err := scanUser(db.QueryRow(ctx, `SELECT `+userColumns+` FROM user_user u WHERE u.id = $1`, id))
	if err != nil {
		user = nil
	}
	if core.NoRows(err) {
		err = nil
	}
	return user, err
}

// Find is the active user with this email and password, or nil.
func Find(ctx context.Context, db *pgxpool.Pool, email, plain string) (*core.User, error) {
	user, err := scanUser(db.QueryRow(ctx, `SELECT `+userColumns+` FROM user_user u WHERE u.email = $1 AND u.is_active`, email))
	hash := user.Password
	switch {
	case core.NoRows(err):
		hash = nobodysHash
	case err != nil:
		return nil, err
	}
	right, old, err := Check(ctx, plain, hash)
	if err != nil || !right || user.ID == 0 {
		return nil, err
	}
	if old { // store it with today's number of rounds, while the password is known
		if user.Password, err = Hash(ctx, plain); err == nil {
			_, err = db.Exec(ctx, `UPDATE user_user SET password = $2 WHERE id = $1 AND password = $3`, user.ID, user.Password, hash)
		}
	}
	return user, err
}

func refresh(r *core.Request) error {
	d, err := validate(r, false, core.Field{Name: "refresh", Required: true})
	if err != nil {
		return err
	}
	id, named, wrong := readToken(r.App.Cfg.SecretKey, d.Values["refresh"].(string), "refresh")
	if wrong != "" {
		return core.Unauthorized(core.Object{{Key: "detail", Value: wrong}, {Key: "code", Value: "token_not_valid"}})
	}
	if named {
		var active bool
		err := r.App.DB.QueryRow(r.Ctx(), `SELECT is_active FROM user_user WHERE id = $1`, id).Scan(&active)
		if err != nil && !core.NoRows(err) {
			return err
		}
		if !active {
			return core.Unauthorized(core.Detail("No active account found for the given token."))
		}
	}
	return r.OK(core.Object{{Key: "access", Value: newToken(r.App.Cfg.SecretKey, "access", id)}})
}

// --- signing up ----------------------------------------------------------------------------------------

const emailTaken = "user with this email already exists."

func register(r *core.Request) error      { return signUp(r, false) }
func registerAdmin(r *core.Request) error { return signUp(r, true) }

func signUp(r *core.Request, admin bool) error {
	var broken error
	fields := []core.Field{
		{Name: "email", Kind: core.Email, Required: true, Max: 254, Then: func(email string) core.Messages {
			var taken bool
			if broken = r.App.DB.QueryRow(r.Ctx(), `SELECT EXISTS (SELECT 1 FROM user_user WHERE email = $1)`, email).Scan(&taken); taken {
				return core.Messages{emailTaken}
			}
			return nil
		}},
		{Name: "password", Required: true, Then: func(plain string) core.Messages { return Problems(plain, nil) }},
		{Name: "first_name", Required: true, Max: 150},
		{Name: "last_name", Required: true, Max: 150},
	}
	if admin {
		fields = append(fields, core.Field{Name: "secret_code", Required: true, Then: func(code string) core.Messages {
			if want := r.App.Cfg.AdminCode; want == "" || !equal(code, want) {
				return core.Messages{"Invalid secret code."}
			}
			return nil
		}})
	}
	d, err := validate(r, false, fields...)
	if broken != nil {
		return broken
	}
	if err != nil {
		return err
	}
	hash, err := Hash(r.Ctx(), d.Values["password"].(string))
	if err != nil {
		return err
	}
	var id int64
	err = r.App.DB.QueryRow(r.Ctx(), `INSERT INTO user_user (password, is_superuser, email, first_name, last_name, is_active, is_staff, date_joined, plan)
		VALUES ($1, $2, $3, $4, $5, true, $2, now(), 'free') RETURNING id`, hash, admin, d.Values["email"], d.Values["first_name"], d.Values["last_name"]).Scan(&id)
	if core.Violates(err, "23505") {
		return core.Invalid(core.Object{{Key: "email", Value: core.Messages{emailTaken}}})
	}
	if err != nil {
		return err
	}
	return r.JSON(http.StatusCreated, newPair(r.App.Cfg.SecretKey, id))
}

// --- the profile ------------------------------------------------------------------------------------------

type info struct {
	Email       string     `json:"email"`
	FirstName   string     `json:"first_name"`
	LastName    string     `json:"last_name"`
	IsStaff     bool       `json:"is_staff"`
	IsSuperuser bool       `json:"is_superuser"`
	LastLogin   *core.Time `json:"last_login"`
	DateJoined  core.Time  `json:"date_joined"`
	Picture     *string    `json:"profile_picture"`
	Plan        string     `json:"plan"`
}

func showInfo(r *core.Request, u *core.User) error {
	return r.OK(info{u.Email, u.FirstName, u.LastName, u.IsStaff, u.IsSuperuser, (*core.Time)(u.LastLogin), core.Time(u.DateJoined),
		cloud.URL(r.App.Cfg.Cloud, u.Picture, "image"), u.Plan})
}

func myInfo(r *core.Request) error { return showInfo(r, r.User) }

func updateInfo(r *core.Request) error {
	d, err := validate(r, true, core.Field{Name: "first_name", Required: true, Max: 150}, core.Field{Name: "last_name", Required: true, Max: 150}, core.Field{Name: "profile_picture", Kind: core.Image, Null: true})
	if err != nil {
		return err
	}
	picture, change := d.Values["profile_picture"]
	var stored *string
	if u, ok := picture.(*core.Upload); ok {
		text, err := cloud.Upload(r.Ctx(), r.App.Cfg.Cloud, cloud.Profile, u)
		if err != nil {
			return err
		}
		stored = &text
	}
	user, err := scanUser(r.App.DB.QueryRow(r.Ctx(), `UPDATE user_user u SET first_name = coalesce($2::text, first_name), last_name = coalesce($3::text, last_name),
		profile_picture = CASE WHEN $4 THEN $5::text ELSE profile_picture END WHERE id = $1 RETURNING `+userColumns,
		r.User.ID, d.Values["first_name"], d.Values["last_name"], change, stored))
	if err != nil {
		return err
	}
	return showInfo(r, user)
}

func changePassword(r *core.Request) error {
	d, err := validate(r, false, core.Field{Name: "current_password", Required: true}, core.Field{Name: "new_password", Required: true})
	if err != nil {
		return err
	}
	right, _, err := Check(r.Ctx(), d.Values["current_password"].(string), r.User.Password)
	if err != nil {
		return err
	}
	if !right {
		return core.Invalid(core.Detail("Current password is incorrect."))
	}
	plain := d.Values["new_password"].(string)
	if problems := Problems(plain, r.User); problems != nil {
		return core.Invalid(core.Detail(strings.Join(problems, " ")))
	}
	hash, err := Hash(r.Ctx(), plain)
	if err != nil {
		return err
	}
	if _, err := r.App.DB.Exec(r.Ctx(), `UPDATE user_user SET password = $2 WHERE id = $1`, r.User.ID, hash); err != nil {
		return err
	}
	return r.OK(core.Detail("Password changed successfully."))
}

// --- the API key ---------------------------------------------------------------------------------------------

func noKey() error {
	return &core.Error{Status: http.StatusNotFound, Body: core.Detail("No API credentials found.")}
}

func getKey(r *core.Request) error {
	var key string
	var created time.Time
	var active bool
	err := r.App.DB.QueryRow(r.Ctx(), `SELECT key, created_at, is_active FROM user_apicredential WHERE user_id = $1`, r.User.ID).Scan(&key, &created, &active)
	if core.NoRows(err) {
		return noKey()
	}
	if err != nil {
		return err
	}
	return r.OK(core.Object{{Key: "key", Value: key}, {Key: "created_at", Value: core.Time(created)}, {Key: "is_active", Value: active}})
}

func showSecret(r *core.Request, status int, key, secret string, created time.Time) error {
	return r.JSON(status, core.Object{{Key: "key", Value: key}, {Key: "secret", Value: secret}, {Key: "created_at", Value: core.Time(created)}})
}

func newKey(r *core.Request) error {
	exists := func() error {
		return &core.Error{Status: http.StatusConflict,
			Body: core.Detail("Active credentials already exist. DELETE to revoke, or POST to /rotate/ to refresh the secret.")}
	}
	var there bool
	if err := r.App.DB.QueryRow(r.Ctx(), `SELECT EXISTS (SELECT 1 FROM user_apicredential WHERE user_id = $1)`, r.User.ID).Scan(&there); err != nil {
		return err
	}
	if there {
		return exists()
	}
	key, secret := randomHex(20), randomHex(20)
	hash, err := Hash(r.Ctx(), secret)
	if err != nil {
		return err
	}
	var created time.Time
	err = r.App.DB.QueryRow(r.Ctx(), `INSERT INTO user_apicredential (key, secret_hash, created_at, is_active, user_id)
		VALUES ($1, $2, clock_timestamp(), true, $3) RETURNING created_at`, key, hash, r.User.ID).Scan(&created)
	if core.Violates(err, "23505") {
		return exists()
	}
	if err != nil {
		return err
	}
	return showSecret(r, http.StatusCreated, key, secret, created)
}

func deleteKey(r *core.Request) error {
	done, err := r.App.DB.Exec(r.Ctx(), `DELETE FROM user_apicredential WHERE user_id = $1`, r.User.ID)
	if err != nil {
		return err
	}
	if done.RowsAffected() == 0 {
		return noKey()
	}
	return r.NoContent()
}

func rotateKey(r *core.Request) error {
	var id int64
	err := r.App.DB.QueryRow(r.Ctx(), `SELECT id FROM user_apicredential WHERE user_id = $1`, r.User.ID).Scan(&id)
	if core.NoRows(err) {
		return noKey()
	}
	if err != nil {
		return err
	}
	secret := randomHex(20)
	hash, err := Hash(r.Ctx(), secret)
	if err != nil {
		return err
	}
	var key string
	var created time.Time
	err = r.App.DB.QueryRow(r.Ctx(), `UPDATE user_apicredential SET secret_hash = $2 WHERE id = $1 RETURNING key, created_at`, id, hash).Scan(&key, &created)
	if core.NoRows(err) { // deleted in the meantime
		return noKey()
	}
	if err != nil {
		return err
	}
	return showSecret(r, http.StatusOK, key, secret, created)
}
