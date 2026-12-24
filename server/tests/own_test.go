package tests

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"pwb/internal/app"
	"pwb/internal/core"
	"pwb/internal/migrate"
)

// Without PWB_TEST_URL the tests start this program themselves, on a database of their own. It is
// made on the Postgres server at PWB_TEST_SERVER.
func ownDatabase() (string, error) {
	address := os.Getenv("PWB_TEST_SERVER")
	if address == "" {
		address = "postgres://pwb:pwb@localhost:55432/"
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, address+"postgres")
	if err != nil {
		return "", err
	}
	defer conn.Close(ctx)
	name := fmt.Sprintf("pwb_test_%d", os.Getpid())
	if _, err := conn.Exec(ctx, `CREATE DATABASE `+name); err != nil {
		return "", err
	}
	cleanUp = func() {
		if conn, err := pgx.Connect(ctx, address+"postgres"); err == nil {
			_, _ = conn.Exec(ctx, `DROP DATABASE `+name+` WITH (FORCE)`)
			_ = conn.Close(ctx)
		}
	}
	ownAddress = address + name
	return ownAddress, nil
}

var (
	ownAddress string
	cleanUp    func()
	ownOnce    sync.Once
	ownURL     string
	program    *app.Program
)

func TestMain(m *testing.M) {
	code := m.Run()
	if cleanUp != nil {
		cleanUp()
	}
	os.Exit(code)
}

func ownServer(t testing.TB) string {
	ownOnce.Do(func() {
		server := httptest.NewUnstartedServer(nil)
		cfg := &core.Config{SecretKey: secretKey, DatabaseURL: ownAddress, DBMaxConns: 5, AdminCode: adminCode, UpgradeEmail: "upgrade@example.com", TrustProxy: true,
			APIBaseURL: "http://" + server.Listener.Addr().String(),
			Cloud:      core.Cloud{Name: "democloud", Key: "1234567890", Secret: "cloudsecret", UploadPrefix: fmt.Sprintf("http://127.0.0.1:%d", theCloud.port)}}
		cfg.Init()
		var err error
		if program, err = app.New(context.Background(), cfg); err != nil {
			t.Fatal(err)
		}
		server.Config.Handler = program.Handler
		server.Start()
		ownURL = server.URL
	})
	return ownURL
}

// migrateOwn makes the tables before the first test empties them.
func migrateOwn() error {
	pool, err := core.Connect(context.Background(), &core.Config{DatabaseURL: ownAddress, DBMaxConns: 2})
	if err != nil {
		return err
	}
	defer pool.Close()
	return migrate.Up(context.Background(), pool)
}
