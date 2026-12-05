package admin

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"path/filepath"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	server "github.com/golem-mc/golem/internal/server"
	"github.com/google/uuid"
)

type usercacheRecord struct {
	UUID      string `json:"uuid"`
	Name      string `json:"name"`
	ExpiresOn string `json:"expiresOn"`
}

func usercacheStamp() string {
	return time.Now().AddDate(0, 1, 0).Format("2006-01-02 15:04:05 -0700")
}

func usercacheAt(t *testing.T, records ...usercacheRecord) func(*server.Server) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "usercache.json")
	servertest.WriteJSONList(t, path, records)
	return func(s *server.Server) { s.SetUsercacheFile(path) }
}

func TestUsercacheKeepsJoinedPlayers(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, _, _, _ := servertest.AdminPair(t, cfg, usercacheAt(t))

	records := servertest.ReadListFile[usercacheRecord](t, srv.UsercacheFile())
	if len(records) != 2 {
		t.Fatalf("usercache.json holds %d entries, want Alice and Bob", len(records))
	}
	if records[0].Name != "Bob" || records[0].UUID != protocol.OfflineUUID("Bob").String() {
		t.Errorf("front usercache entry = %+v, want Bob, who joined last, under his UUID", records[0])
	}
	if records[1].Name != "Alice" || records[1].UUID != protocol.OfflineUUID("Alice").String() {
		t.Errorf("second usercache entry = %+v, want Alice", records[1])
	}
	now := time.Now()
	earliest, latest := now.AddDate(0, 0, 28), now.AddDate(0, 0, 31)
	for _, record := range records {
		expires, err := time.Parse("2006-01-02 15:04:05 -0700", record.ExpiresOn)
		if err != nil {
			t.Errorf("usercache entry %s expiresOn %q does not read", record.Name, record.ExpiresOn)
			continue
		}
		if expires.Before(earliest.Add(-time.Hour)) || expires.After(latest.Add(time.Hour)) {
			t.Errorf("usercache entry %s expiresOn %q, want a month out", record.Name, record.ExpiresOn)
		}
	}
}

func TestUsercacheResolvesPlayersWhoLeft(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Alice"), usercacheAt(t),
		servertest.WriteAdminFiles(t, nil, nil, nil))

	alice := connect().Join("Alice")

	bob := connect().Join("Bob")
	bobID := alice.ExpectPlayerAdded("Bob")
	alice.ExpectAnnouncement("multiplayer.player.joined", "Bob")

	bob.Disconnect()
	alice.ExpectPlayerRemoved(bobID, "Bob")
	alice.ExpectAnnouncement("multiplayer.player.left", "Bob")

	alice.ChatCommand("op bob")
	alice.ExpectCommandFeedbackText("commands.op.success", protocol.Text{Text: "Bob"})
	ops := servertest.ReadListFile[servertest.OpRecord](t, srv.OpsFile())
	if len(ops) != 2 || ops[1].UUID != protocol.OfflineUUID("Bob").String() || ops[1].Name != "Bob" {
		t.Errorf("ops.json = %+v, want Bob op'd under the UUID he joined with", ops)
	}

	alice.ChatCommand("ban bob Left")
	alice.ExpectCommandFeedbackText("commands.ban.success",
		protocol.Text{Text: "Bob"}, protocol.Text{Text: "Left"})
	records := servertest.ReadListFile[servertest.BanRecord](t, srv.BannedPlayersFile())
	if len(records) != 1 || records[0].UUID != protocol.OfflineUUID("Bob").String() ||
		records[0].Name != "Bob" || records[0].Reason != "Left" {
		t.Errorf("banned-players.json = %+v, want Bob banned under the UUID he joined with", records)
	}

	alice.ChatCommand("whitelist add Bob")
	alice.ExpectCommandFeedbackText("commands.whitelist.add.success", protocol.Text{Text: "Bob"})
	listed := servertest.ReadListFile[servertest.WhitelistRecord](t, srv.WhitelistFile())
	if len(listed) != 1 || listed[0].UUID != protocol.OfflineUUID("Bob").String() || listed[0].Name != "Bob" {
		t.Errorf("whitelist.json = %+v, want Bob listed under the UUID he joined with", listed)
	}

	alice.Disconnect()
}

func TestUsercacheDropsUnreadableEntries(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	badUUID := usercacheRecord{UUID: "not-a-uuid", Name: "Ghost", ExpiresOn: usercacheStamp()}
	badStamp := usercacheRecord{UUID: uuid.Must(uuid.NewRandom()).String(), Name: "Phantom", ExpiresOn: "not a date"}
	srv, _ := servertest.Join(t, cfg, "Alice", usercacheAt(t, badUUID, badStamp))

	records := servertest.ReadListFile[usercacheRecord](t, srv.UsercacheFile())
	if len(records) != 1 || records[0].Name != "Alice" {
		t.Errorf("usercache.json = %+v, want only Alice, the unreadable entries dropped", records)
	}
}

func TestUsercacheSurvivesRestart(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	steve := uuid.Must(uuid.NewRandom())
	dir := t.TempDir()
	usercachePath := filepath.Join(dir, "usercache.json")
	bansPath := filepath.Join(dir, "banned-players.json")
	whitelistPath := filepath.Join(dir, "whitelist.json")
	opsPath := filepath.Join(dir, "ops.json")
	seed := []usercacheRecord{{UUID: steve.String(), Name: "Steve", ExpiresOn: usercacheStamp()}}
	servertest.WriteJSONList(t, usercachePath, seed)
	servertest.WriteJSONList(t, bansPath, []servertest.BanRecord{})
	servertest.WriteJSONList(t, whitelistPath, []servertest.WhitelistRecord{})
	servertest.WriteJSONList(t, opsPath, []servertest.OpRecord{})
	point := func(s *server.Server) {
		s.SetUsercacheFile(usercachePath)
		s.SetBannedPlayersFile(bansPath)
		s.SetWhitelistFile(whitelistPath)
		s.SetOpsFile(opsPath)
	}

	srv, _, alice := servertest.AdminSolo(t, cfg, point)
	alice.Disconnect()
	srv.Shutdown()

	restarted := *cfg
	srv2, _ := servertest.Start(t, &restarted, point)

	if reply := srv2.RunLine("ban alice"); len(reply) != 1 || reply[0].Translate != "commands.ban.success" {
		t.Fatalf("ban alice after the restart answered %v, want commands.ban.success", reply)
	}
	records := servertest.ReadListFile[servertest.BanRecord](t, srv2.BannedPlayersFile())
	if len(records) != 1 || records[0].UUID != protocol.OfflineUUID("Alice").String() ||
		records[0].Name != "Alice" {
		t.Errorf("banned-players.json = %+v, want Alice under the UUID her join cached", records)
	}

	if reply := srv2.RunLine("op Steve"); len(reply) != 1 || reply[0].Translate != "commands.op.success" {
		t.Fatalf("op Steve after the restart answered %v, want commands.op.success", reply)
	}
	ops := servertest.ReadListFile[servertest.OpRecord](t, srv2.OpsFile())
	if len(ops) != 1 || ops[0].UUID != steve.String() || ops[0].Name != "Steve" {
		t.Errorf("ops.json = %+v, want Steve under the UUID the cache holds", ops)
	}
	entries := servertest.ReadListFile[usercacheRecord](t, srv2.UsercacheFile())
	if len(entries) != 2 || entries[0].Name != "Alice" || entries[1].Name != "Steve" ||
		entries[1].ExpiresOn != seed[0].ExpiresOn {
		t.Errorf("usercache.json after the restart = %+v, want Alice's join and Steve's seed", entries)
	}
}
