package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	return path
}

func TestLoadCreatesDefaultFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !ValidManagementSecret(cfg.ManagementServerSecret) {
		t.Errorf("management-server-secret = %q, want 40 alphanumeric characters", cfg.ManagementServerSecret)
	}
	defaults := loadDefaults()
	defaults.ManagementServerSecret = cfg.ManagementServerSecret
	if *cfg != *defaults {
		t.Errorf("config = %+v, want defaults %+v", cfg, defaults)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("config file was not created: %v", err)
	}
	for _, want := range []string{"motd=A Go Minecraft Server", "server-port=25565", "max-players=20", "white-list=true"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("config file missing %q, got:\n%s", want, data)
		}
	}

	reloaded, err := Load(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if *reloaded != *cfg {
		t.Errorf("reloaded = %+v, want %+v", reloaded, cfg)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(after) != string(data) {
		t.Errorf("reload rewrote the file:\n%s\nwant:\n%s", after, data)
	}
}

func TestLoadExistingFile(t *testing.T) {
	content := "# a comment\n" +
		"!another comment\n" +
		"motd=Hello \\u00dcbung\n" +
		"server-port: 25566\n" +
		"server-ip 127.0.0.1\n" +
		"max-players =  42 \n" +
		"online-mode=false\n" +
		"enable-status=true\n" +
		"hide-online-players=true\n" +
		"view-distance=16\n" +
		"simulation-distance=6\n" +
		"level-name=survival\n" +
		"unknown-key=ignored\n"
	path := writeConfig(t, content)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	want := Config{
		ServerIP:                       "127.0.0.1",
		ServerPort:                     25566,
		MOTD:                           "Hello Übung",
		MaxPlayers:                     42,
		OnlineMode:                     false,
		EnableStatus:                   true,
		HideOnlinePlayers:              true,
		ViewDistance:                   16,
		SimulationDistance:             6,
		LevelName:                      "survival",
		LevelType:                      "minecraft:normal",
		GeneratorSettings:              "{}",
		InitialEnabledPacks:            "vanilla",
		AutoSaveTicks:                  6000,
		PauseWhenEmptySeconds:          60,
		ChatSpamThresholdSeconds:       10,
		CommandSpamThresholdSeconds:    10,
		GameMode:                       "survival",
		Difficulty:                     "easy",
		OpPermissionLevel:              4,
		RconPort:                       25575,
		BroadcastRconToOps:             true,
		BroadcastConsoleToOps:          true,
		EntityBroadcastRangePercentage: 100,
		MaxWorldSize:                   29999984,
		MaxChainedNeighborUpdates:      1000000,
		LogIPs:                         true,
		FunctionPermissionLevel:        2,
		QueryPort:                      25565,
		NetworkCompressionThreshold:    256,
		RegionFileCompression:          "deflate",
		SyncChunkWrites:                true,
		EnforceSecureProfile:           true,
		GenerateStructures:             true,
		SpawnProtection:                16,
		WhiteList:                      true,
		MaxTickTime:                    60000,
		MaxTNTPerTick:                  100,
		ManagementServerHost:           "localhost",
		ManagementServerTLSEnabled:     true,
		ManagementServerSecret:         cfg.ManagementServerSecret,
		Universe:                       ".",
	}
	if *cfg != want {
		t.Errorf("config = %+v, want %+v", cfg, want)
	}
}

func TestLoadInvalidValueFallsBackToDefault(t *testing.T) {
	path := writeConfig(t, "server-port=not-a-number\nmotd=Test\n")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.ServerPort != Default().ServerPort {
		t.Errorf("ServerPort = %d, want default %d", cfg.ServerPort, Default().ServerPort)
	}
	if cfg.MOTD != "Test" {
		t.Errorf("MOTD = %q, want %q", cfg.MOTD, "Test")
	}
}

func TestLoadRejectsLevelNamesOutsideTheDirectory(t *testing.T) {
	for _, value := range []string{"", "   ", ".", "..", "../elsewhere", "/etc", `worlds\survival`} {
		name := "unchanged"
		if err := parseLevelName(value, &name); err == nil {
			t.Errorf("level-name=%q was accepted as %q", value, name)
		}
		if name != "unchanged" {
			t.Errorf("level-name=%q was rejected but still set %q", value, name)
		}
	}

	path := writeConfig(t, "level-name=../elsewhere\n")
	if cfg, err := Load(path); err != nil {
		t.Fatalf("load: %v", err)
	} else if cfg.LevelName != Default().LevelName {
		t.Errorf("level name = %q, want the default %q", cfg.LevelName, Default().LevelName)
	}

	path = writeConfig(t, "level-name=survival \n")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.LevelName != "survival" {
		t.Errorf("level name = %q, want %q", cfg.LevelName, "survival")
	}
}

func TestLoadRejectsDistancesOutOfRange(t *testing.T) {
	for _, value := range []string{"0", "1", "33", "-4"} {
		content := "view-distance=" + value + "\nsimulation-distance=" + value + "\n"
		path := writeConfig(t, content)

		cfg, err := Load(path)
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		if cfg.ViewDistance != Default().ViewDistance {
			t.Errorf("view-distance=%s gave %d, want the default %d", value, cfg.ViewDistance, Default().ViewDistance)
		}
		if cfg.SimulationDistance != Default().SimulationDistance {
			t.Errorf("simulation-distance=%s gave %d, want the default %d",
				value, cfg.SimulationDistance, Default().SimulationDistance)
		}
	}

	content := fmt.Sprintf("view-distance=%d\nsimulation-distance=%d\n", MinDistance, MaxDistance)
	path := writeConfig(t, content)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.ViewDistance != MinDistance || cfg.SimulationDistance != MaxDistance {
		t.Errorf("distances = %d/%d, want %d/%d",
			cfg.ViewDistance, cfg.SimulationDistance, MinDistance, MaxDistance)
	}
}

func TestLoadAddsMissingKeys(t *testing.T) {
	path := writeConfig(t, "motd=Only the MOTD\n")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.MOTD != "Only the MOTD" {
		t.Errorf("MOTD = %q, want %q", cfg.MOTD, "Only the MOTD")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(string(data), "max-players=20") {
		t.Errorf("missing key was not written back, got:\n%s", data)
	}
}

func TestSavePreservesCommentsAndUnknownKeys(t *testing.T) {
	content := "# my own note about the MOTD\n" +
		"motd=Custom\n" +
		"# a setting this build does not know yet\n" +
		"level-seed=12345\n"
	path := writeConfig(t, content)

	if _, err := Load(path); err != nil {
		t.Fatalf("load: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	got := string(data)
	for _, want := range []string{
		"# my own note about the MOTD",
		"motd=Custom",
		"# a setting this build does not know yet",
		"level-seed=12345",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("rewritten file lost %q, got:\n%s", want, got)
		}
	}

	reloaded, err := Load(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.MOTD != "Custom" {
		t.Errorf("MOTD = %q, want %q", reloaded.MOTD, "Custom")
	}
}

func TestSaveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	cfg := Default()
	cfg.MOTD = "§6Grüße, 世界! 😀 = : # \\ end"
	cfg.ServerIP = "0.0.0.0"
	cfg.MaxPlayers = 100

	if err := cfg.Save(path); err != nil {
		t.Fatalf("save: %v", err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if *loaded != *cfg {
		t.Errorf("round trip = %+v, want %+v", loaded, cfg)
	}
}

func TestAddr(t *testing.T) {
	cfg := Default()
	if got := cfg.Addr(); got != ":25565" {
		t.Errorf("Addr() = %q, want %q", got, ":25565")
	}
	cfg.ServerIP = "127.0.0.1"
	if got := cfg.Addr(); got != "127.0.0.1:25565" {
		t.Errorf("Addr() = %q, want %q", got, "127.0.0.1:25565")
	}
}

func TestLoadKeys(t *testing.T) {
	const pack = "0123456789abcdef0123456789abcdef01234567"
	const layers = `{"layers":[{"block":"minecraft:stone","height":2}],"biome":"minecraft:desert"}`
	for _, tc := range []struct {
		name, props string
		want        func(*Config)
	}{
		{"flat world and seed", "level-type=minecraft\\:flat\nlevel-seed=-12345 \n", func(c *Config) { c.LevelType = "minecraft:flat"; c.LevelSeed = "-12345" }},
		{"gamemode case", "gamemode=Survival\n", func(c *Config) { c.GameMode = "survival" }},
		{"gamemode spaces", "gamemode= CREATIVE \n", func(c *Config) { c.GameMode = "creative" }},
		{"gamemode adventure", "gamemode=adventure\n", func(c *Config) { c.GameMode = "adventure" }},
		{"gamemode spectator", "gamemode=spectator\n", func(c *Config) { c.GameMode = "spectator" }},
		{"gamemode unknown", "gamemode=hardcore-with-extra-cheese\n", func(*Config) {}},
		{"difficulty case", "difficulty=HARD\n", func(c *Config) { c.Difficulty = "hard" }},
		{"difficulty spaces", "difficulty= Easy \n", func(c *Config) { c.Difficulty = "easy" }},
		{"difficulty peaceful", "difficulty=peaceful\n", func(c *Config) { c.Difficulty = "peaceful" }},
		{"difficulty unknown", "difficulty=impossible\n", func(*Config) {}},
		{"op level 0", "op-permission-level=0\n", func(c *Config) { c.OpPermissionLevel = 0 }},
		{"op level 3", "op-permission-level=3\n", func(c *Config) { c.OpPermissionLevel = 3 }},
		{"op level clamps low", "op-permission-level=-3\n", func(c *Config) { c.OpPermissionLevel = 0 }},
		{"op level clamps high", "op-permission-level=9\n", func(c *Config) { c.OpPermissionLevel = 4 }},
		{"op level not a number", "op-permission-level=owner\n", func(*Config) {}},
		{"compression 64", "network-compression-threshold=64\n", func(c *Config) { c.NetworkCompressionThreshold = 64 }},
		{"compression off", "network-compression-threshold=-5\n", func(c *Config) { c.NetworkCompressionThreshold = -5 }},
		{"accepts transfers", "accepts-transfers=true\n", func(c *Config) { c.AcceptsTransfers = true }},
		{"bug report link", "bug-report-link=https://example.org/x\n", func(c *Config) { c.BugReportLink = "https://example.org/x" }},
		{"bug report link empty authority", "bug-report-link=http:///x\n", func(c *Config) { c.BugReportLink = "http:///x" }},
		{"bug report link opaque", "bug-report-link=http:x\n", func(c *Config) { c.BugReportLink = "http:x" }},
		{"bug report link spaces", "bug-report-link= https://example.org/x \n", func(c *Config) { c.BugReportLink = "https://example.org/x" }},
		{"bug report link scheme case", "bug-report-link=HTTP://example.org/x\n", func(c *Config) { c.BugReportLink = "HTTP://example.org/x" }},
		{"rcon", "enable-rcon=true\nrcon.port=25576\nrcon.password=sesame\nbroadcast-rcon-to-ops=false\n", func(c *Config) {
			c.EnableRcon, c.RconPort, c.RconPassword, c.BroadcastRconToOps = true, 25576, "sesame", false
		}},
		{"resource pack", "resource-pack=https://example.org/p.zip\nresource-pack-id=11111111-2222-3333-4444-555555555555\n" +
			"resource-pack-sha1=" + pack + "\nresource-pack-prompt={\"text\":\"hi\"}\nrequire-resource-pack=true\n", func(c *Config) {
			c.ResourcePack, c.ResourcePackID, c.ResourcePackSHA1 = "https://example.org/p.zip", "11111111-2222-3333-4444-555555555555", pack
			c.ResourcePackPrompt, c.RequireResourcePack = `{"text":"hi"}`, true
		}},
		{"clamps", "entity-broadcast-range-percentage=5000\nmax-world-size=0\nfunction-permission-level=9\n", func(c *Config) {
			c.EntityBroadcastRangePercentage, c.MaxWorldSize, c.FunctionPermissionLevel = 1000, 1, 4
		}},
		{"unparseable numbers", "entity-broadcast-range-percentage=lots\nmax-world-size=\nfunction-permission-level=x\n", func(*Config) {}},
		{"false booleans", "broadcast-console-to-ops=false\nlog-ips=false\ngenerate-structures=false\n", func(c *Config) {
			c.BroadcastConsoleToOps, c.LogIPs, c.GenerateStructures = false, false, false
		}},
		{"idle timeout", "player-idle-timeout=7\n", func(c *Config) { c.PlayerIdleTimeout = 7 }},
		{"generator settings", "generator-settings=" + strings.NewReplacer(":", "\\:").Replace(layers) + "\n", func(c *Config) { c.GeneratorSettings = layers }},
		{"management server", "management-server-enabled=true\nmanagement-server-host=0.0.0.0\nmanagement-server-port=25585\n" +
			"management-server-tls-enabled=false\nmanagement-server-tls-keystore=ks.p12\nmanagement-server-tls-keystore-password=pw\n" +
			"management-server-allowed-origins=http://a,http://b\nstatus-heartbeat-interval=30\n", func(c *Config) {
			c.ManagementServerEnabled, c.ManagementServerHost, c.ManagementServerPort = true, "0.0.0.0", 25585
			c.ManagementServerTLSEnabled, c.ManagementServerTLSKeystore, c.ManagementServerTLSKeystorePassword = false, "ks.p12", "pw"
			c.ManagementServerAllowedOrigins, c.StatusHeartbeatInterval = "http://a,http://b", 30
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Load(writeConfig(t, tc.props))
			if err != nil {
				t.Fatalf("load: %v", err)
			}
			want := loadDefaults()
			want.ManagementServerSecret = got.ManagementServerSecret
			tc.want(want)
			if *got != *want {
				t.Errorf("config = %+v, want %+v", got, want)
			}
		})
	}
}

func TestDefaultFileHasEveryKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	props, err := loadProperties(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	for _, f := range fields {
		if got, ok := props.Get(f.key); !ok || got != f.get(cfg) {
			t.Errorf("%s = %q (present %v), want %q", f.key, got, ok, f.get(cfg))
		}
	}
}

func TestLoadWritesBackAFreshManagementSecret(t *testing.T) {
	path := writeConfig(t, "motd=x\n")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !ValidManagementSecret(cfg.ManagementServerSecret) {
		t.Fatalf("management-server-secret = %q, want 40 alphanumeric characters", cfg.ManagementServerSecret)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "management-server-secret="+cfg.ManagementServerSecret+"\n") {
		t.Errorf("the secret was not written back:\n%s", data)
	}
	reloaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.ManagementServerSecret != cfg.ManagementServerSecret {
		t.Errorf("reload secret = %q, want the saved %q", reloaded.ManagementServerSecret, cfg.ManagementServerSecret)
	}
	if other := GenerateManagementSecret(); other == cfg.ManagementServerSecret || !ValidManagementSecret(other) {
		t.Errorf("a second secret %q is invalid or repeats the first", other)
	}

	empty, err := Load(writeConfig(t, "management-server-secret=\n"))
	if err != nil {
		t.Fatal(err)
	}
	if empty.ManagementServerSecret != "" {
		t.Errorf("management-server-secret= loaded as %q, want empty", empty.ManagementServerSecret)
	}
	if Default().ManagementServerSecret != "" {
		t.Error("Default() has a management secret")
	}
}

func TestValidManagementSecret(t *testing.T) {
	for s, want := range map[string]bool{
		strings.Repeat("a1", 20):          true,
		strings.Repeat("Z9", 20):          true,
		"short":                           false,
		"":                                false,
		strings.Repeat("a", 41):           false,
		strings.Repeat("a", 39) + "-":     false,
		strings.Repeat("a", 39) + "é"[:1]: false,
	} {
		if got := ValidManagementSecret(s); got != want {
			t.Errorf("ValidManagementSecret(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestLoadLegacyKeys(t *testing.T) {
	path := writeConfig(t, "resource-pack=https://x/p.zip\nresource-pack-hash=0123456789abcdef0123456789abcdef01234567\n"+
		"announce-player-achievements=false\n")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.LegacyResourcePackHash != "0123456789abcdef0123456789abcdef01234567" || cfg.LegacyAnnounceAchievements != "false" {
		t.Errorf("legacy = %q %q", cfg.LegacyResourcePackHash, cfg.LegacyAnnounceAchievements)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "resource-pack-hash=") || strings.Contains(string(data), "announce-player-achievements") {
		t.Errorf("rewritten file keeps a legacy key:\n%s", data)
	}
	path = writeConfig(t, "")
	if _, err := Load(path); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	if strings.Contains(string(data), "resource-pack-hash") || strings.Contains(string(data), "announce-player-achievements") {
		t.Errorf("default file has legacy keys:\n%s", data)
	}
}
