package errodb

import (
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func testSSHPublicKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519 key: %v", err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatalf("new ssh public key: %v", err)
	}
	return sshPub
}

func TestBuildMySQLDSN(t *testing.T) {
	cfg := &DBConfig{
		User:     "stats_user",
		Password: "p@ss/w:o?r&d%#+=1",
		DBName:   "tau_erro",
		TLS:      "true",
	}

	dsn := buildMySQLDSN(cfg, "tcp", "127.0.0.1:3306")
	parsed, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatalf("ParseDSN(%q) failed: %v", dsn, err)
	}
	if parsed.User != cfg.User {
		t.Fatalf("user mismatch: got %q, want %q", parsed.User, cfg.User)
	}
	if parsed.Passwd != cfg.Password {
		t.Fatalf("password mismatch: got %q, want %q", parsed.Passwd, cfg.Password)
	}
	if parsed.DBName != cfg.DBName {
		t.Fatalf("dbname mismatch: got %q, want %q", parsed.DBName, cfg.DBName)
	}
	if parsed.Net != "tcp" || parsed.Addr != "127.0.0.1:3306" {
		t.Fatalf("network/addr mismatch: got %s(%s)", parsed.Net, parsed.Addr)
	}
	if !parsed.ParseTime {
		t.Fatalf("expected ParseTime=true")
	}
	if parsed.TLSConfig != "true" {
		t.Fatalf("expected TLSConfig=true, got %q", parsed.TLSConfig)
	}
	if parsed.Timeout != 10*time.Second || parsed.ReadTimeout != 90*time.Second || parsed.WriteTimeout != 30*time.Second {
		t.Fatalf("unexpected timeouts: connect=%v read=%v write=%v", parsed.Timeout, parsed.ReadTimeout, parsed.WriteTimeout)
	}
}

func TestBuildSSHHostKeyCallbackDefaultFallback(t *testing.T) {
	emptyHome := t.TempDir()
	t.Setenv("HOME", emptyHome)
	t.Setenv("USERPROFILE", emptyHome)
	t.Setenv("ERRO_SSH_KNOWN_HOSTS", "")
	t.Setenv("ERRO_SSH_REQUIRE_HOST_KEY", "")

	cb, err := buildSSHHostKeyCallback(&DBConfig{})
	if err != nil {
		t.Fatalf("expected fallback callback when host key is not configured, got: %v", err)
	}

	addr := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 22}
	if err := cb("example.test:22", addr, testSSHPublicKey(t)); err != nil {
		t.Fatalf("expected fallback callback to accept host key, got: %v", err)
	}
}

func TestBuildSSHHostKeyCallbackRequireHostKey(t *testing.T) {
	emptyHome := t.TempDir()
	t.Setenv("HOME", emptyHome)
	t.Setenv("USERPROFILE", emptyHome)
	t.Setenv("ERRO_SSH_KNOWN_HOSTS", "")
	t.Setenv("ERRO_SSH_REQUIRE_HOST_KEY", "1")

	_, err := buildSSHHostKeyCallback(&DBConfig{})
	if err == nil {
		t.Fatal("expected error when ERRO_SSH_REQUIRE_HOST_KEY=1 and no known_hosts or host key is configured")
	}
}

func TestBuildSSHHostKeyCallbackFixedHostKey(t *testing.T) {
	goodKey := testSSHPublicKey(t)
	badKey := testSSHPublicKey(t)

	cb, err := buildSSHHostKeyCallback(&DBConfig{
		SSHHostKey: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(goodKey))),
	})
	if err != nil {
		t.Fatalf("buildSSHHostKeyCallback failed: %v", err)
	}

	addr := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 22}
	if err := cb("example.test:22", addr, goodKey); err != nil {
		t.Fatalf("expected good host key to be accepted, got: %v", err)
	}
	if err := cb("example.test:22", addr, badKey); err == nil {
		t.Fatal("expected mismatched host key to be rejected")
	}
}

func TestBuildSSHHostKeyCallbackKnownHosts(t *testing.T) {
	goodKey := testSSHPublicKey(t)
	badKey := testSSHPublicKey(t)

	khPath := filepath.Join(t.TempDir(), "known_hosts")
	line := knownhosts.Line([]string{"example.test:22"}, goodKey) + "\n"
	if err := os.WriteFile(khPath, []byte(line), 0o600); err != nil {
		t.Fatalf("write known_hosts: %v", err)
	}

	cb, err := buildSSHHostKeyCallback(&DBConfig{SSHKnownHosts: khPath})
	if err != nil {
		t.Fatalf("buildSSHHostKeyCallback failed: %v", err)
	}

	addr := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 22}
	if err := cb("example.test:22", addr, goodKey); err != nil {
		t.Fatalf("expected known_hosts key to be accepted, got: %v", err)
	}
	if err := cb("example.test:22", addr, badKey); err == nil {
		t.Fatal("expected unknown host key to be rejected")
	}
}

func TestMySQLSSHTimeouts(t *testing.T) {
	dsn := buildMySQLDSN(&DBConfig{}, "mysql+ssh+example.org:22+1", "127.0.0.1:3306")
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ReadTimeout != 0 || cfg.WriteTimeout != 0 || cfg.Timeout != 10*time.Second {
		t.Fatalf("connect=%v read=%v write=%v", cfg.Timeout, cfg.ReadTimeout, cfg.WriteTimeout)
	}
}
