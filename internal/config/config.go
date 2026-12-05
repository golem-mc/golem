package config

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"net"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/magiconair/properties"
)

const FileName = "server.properties"

const (
	MinDistance = 2
	MaxDistance = 32
)

type Config struct {
	ServerIP                       string
	ServerPort                     int
	MOTD                           string
	MaxPlayers                     int
	OnlineMode                     bool
	EnableStatus                   bool
	HideOnlinePlayers              bool
	NetworkCompressionThreshold    int
	ViewDistance                   int
	SimulationDistance             int
	LevelName                      string
	LevelType                      string
	GeneratorSettings              string
	LevelSeed                      string
	InitialEnabledPacks            string
	InitialDisabledPacks           string
	AutoSaveTicks                  int
	GameMode                       string
	ForceGameMode                  bool
	Difficulty                     string
	Hardcore                       bool
	AllowFlight                    bool
	OpPermissionLevel              int
	SpawnProtection                int
	WhiteList                      bool
	EnforceWhitelist               bool
	EnforceSecureProfile           bool
	PreventChatReports             bool
	AcceptsTransfers               bool
	PlayerIdleTimeout              int
	PauseWhenEmptySeconds          int
	ChatSpamThresholdSeconds       int
	CommandSpamThresholdSeconds    int
	BugReportLink                  string
	EnableCodeOfConduct            bool
	CodeOfConductDir               string
	EnableRcon                     bool
	RconPort                       int
	RconPassword                   string
	BroadcastRconToOps             bool
	BroadcastConsoleToOps          bool
	EntityBroadcastRangePercentage int
	MaxWorldSize                   int
	MaxChainedNeighborUpdates      int
	LogIPs                         bool
	FunctionPermissionLevel        int
	EnableQuery                    bool
	QueryPort                      int
	RegionFileCompression          string
	SyncChunkWrites                bool
	GenerateStructures             bool
	ResourcePack                   string
	ResourcePackID                 string
	ResourcePackSHA1               string
	ResourcePackPrompt             string
	RequireResourcePack            bool
	LegacyResourcePackHash         string
	LegacyAnnounceAchievements     string
	RateLimit                      int
	PreventProxyConnections        bool
	MaxTickTime                    int64
	MaxTNTPerTick                  int

	ManagementServerEnabled             bool
	ManagementServerHost                string
	ManagementServerPort                int
	ManagementServerSecret              string
	ManagementServerTLSEnabled          bool
	ManagementServerTLSKeystore         string
	ManagementServerTLSKeystorePassword string
	ManagementServerAllowedOrigins      string
	StatusHeartbeatInterval             int

	Universe            string
	SafeMode            bool
	ServerID            string
	Demo                bool
	BonusChest          bool
	ForceUpgrade        bool
	EraseCache          bool
	RecreateRegionFiles bool
}

func (c *Config) EnforcesSecureChat() bool {
	return !c.PreventChatReports && c.EnforceSecureProfile && c.OnlineMode
}

func (c *Config) AdvertisesSecureChat() bool {
	return c.PreventChatReports || c.EnforcesSecureChat()
}

func Default() *Config {
	return &Config{
		ServerIP:   "",
		ServerPort: 25565,
		// Deliberately not vanilla's "A Minecraft Server".
		MOTD:                           "A Go Minecraft Server",
		MaxPlayers:                     20,
		OnlineMode:                     true,
		EnforceSecureProfile:           true,
		EnableStatus:                   true,
		NetworkCompressionThreshold:    256,
		ViewDistance:                   10,
		SimulationDistance:             10,
		LevelName:                      "world",
		Universe:                       ".",
		LevelType:                      "minecraft:normal",
		GeneratorSettings:              "{}",
		LevelSeed:                      "",
		InitialEnabledPacks:            "vanilla",
		AutoSaveTicks:                  6000,
		PauseWhenEmptySeconds:          60,
		ChatSpamThresholdSeconds:       10,
		CommandSpamThresholdSeconds:    10,
		GameMode:                       "survival",
		Difficulty:                     "easy",
		OpPermissionLevel:              4,
		SpawnProtection:                16,
		RegionFileCompression:          "deflate",
		SyncChunkWrites:                true,
		GenerateStructures:             true,
		EnableRcon:                     false,
		RconPort:                       25575,
		RconPassword:                   "",
		BroadcastRconToOps:             true,
		BroadcastConsoleToOps:          true,
		EntityBroadcastRangePercentage: 100,
		MaxWorldSize:                   29999984,
		MaxChainedNeighborUpdates:      1000000,
		LogIPs:                         true,
		FunctionPermissionLevel:        2,
		EnableQuery:                    false,
		QueryPort:                      25565,
		MaxTickTime:                    60000,
		MaxTNTPerTick:                  100,

		ManagementServerHost:       "localhost",
		ManagementServerTLSEnabled: true,
	}
}

type field struct {
	key     string
	comment string
	get     func(*Config) string
	set     func(*Config, string) error
}

func boolField(key, comment string, p func(*Config) *bool) field {
	return field{
		key:     key,
		comment: comment,
		get:     func(c *Config) string { return strconv.FormatBool(*p(c)) },
		set:     func(c *Config, v string) error { return parseBool(v, p(c)) },
	}
}

func intField(key, comment string, p func(*Config) *int, parse func(string, *int) error) field {
	return field{
		key:     key,
		comment: comment,
		get:     func(c *Config) string { return strconv.Itoa(*p(c)) },
		set:     func(c *Config, v string) error { return parse(v, p(c)) },
	}
}

func stringField(key, comment string, p func(*Config) *string, trim bool) field {
	return field{
		key:     key,
		comment: comment,
		get:     func(c *Config) string { return *p(c) },
		set: func(c *Config, v string) error {
			if trim {
				v = strings.TrimSpace(v)
			}
			*p(c) = v
			return nil
		},
	}
}

func clamp(lo, hi int) func(string, *int) error {
	return func(v string, dst *int) error { return parseClampedInt(v, dst, lo, hi) }
}

var fields = []field{
	stringField("server-ip", "IP address to bind to. Empty binds to all interfaces.", func(c *Config) *string { return &c.ServerIP }, false),
	intField("server-port", "TCP port to listen on.", func(c *Config) *int { return &c.ServerPort }, parseInt),
	stringField("motd", "Message shown in the server list.", func(c *Config) *string { return &c.MOTD }, false),
	intField("max-players", "Player slots reported in the server list.", func(c *Config) *int { return &c.MaxPlayers }, parseInt),
	{
		key:     "level-name",
		comment: "Directory the world is kept in, relative to the working directory.",
		get:     func(c *Config) string { return c.LevelName },
		set:     func(c *Config, v string) error { return parseLevelName(v, &c.LevelName) },
	},
	stringField("level-type", "Kind of world to generate when the world is first created: minecraft:normal for the seeded overworld, minecraft:flat for the flat one, minecraft:large_biomes or minecraft:amplified for the overworld with those noise settings.", func(c *Config) *string { return &c.LevelType }, true),
	stringField("generator-settings", "JSON of the flat world's layers and biome, used when a minecraft:flat world is created; {} keeps the default bedrock, dirt and grass layers.", func(c *Config) *string { return &c.GeneratorSettings }, true),
	stringField("level-seed", "Seed of world generation, used when the world is first created. Empty picks a random seed, a number is used as is, and any other text is hashed like Java's String.hashCode.", func(c *Config) *string { return &c.LevelSeed }, true),
	stringField("initial-enabled-packs", "Comma-separated data packs a new world starts with enabled.", func(c *Config) *string { return &c.InitialEnabledPacks }, true),
	stringField("initial-disabled-packs", "Comma-separated data packs a new world starts with disabled.", func(c *Config) *string { return &c.InitialDisabledPacks }, true),
	intField("view-distance", "How far the world is sent around a player, in chunks (2-32). A client that asks for less than this is served what it asked for.", func(c *Config) *int { return &c.ViewDistance }, parseDistance),
	intField("simulation-distance", "How far the world is simulated around a player, in chunks (2-32). Nothing is simulated yet; the client is only told the distance.", func(c *Config) *int { return &c.SimulationDistance }, parseDistance),
	boolField("online-mode", "Verify players against Mojang's authentication servers.", func(c *Config) *bool { return &c.OnlineMode }),
	boolField("enable-status", "Answer server list queries.", func(c *Config) *bool { return &c.EnableStatus }),
	boolField("hide-online-players", "Leave the player sample out of the server list.", func(c *Config) *bool { return &c.HideOnlinePlayers }),
	intField("network-compression-threshold", "Packet size from which outgoing packets are compressed. A negative value disables compression.", func(c *Config) *int { return &c.NetworkCompressionThreshold }, parseInt32),
	boolField("enable-rcon", "Listen for remote console (RCON) connections on rcon.port.", func(c *Config) *bool { return &c.EnableRcon }),
	intField("auto-save-ticks", "How often to save loaded chunks to disk, in ticks (20 = 1 second). 0 disables the auto-save. The vanilla server defaults to 6000 (5 minutes).", func(c *Config) *int { return &c.AutoSaveTicks }, parseAutoSaveTicks),
	intField("pause-when-empty-seconds", "Seconds the server may stand empty before the world stops ticking until a player joins. 0 or less never pauses. The vanilla server defaults to 60.", func(c *Config) *int { return &c.PauseWhenEmptySeconds }, parseInt),
	{
		key:     "gamemode",
		comment: "Game mode new players join in: survival, creative, adventure or spectator, or the mode's protocol number.",
		get:     func(c *Config) string { return c.GameMode },
		set:     func(c *Config, v string) error { return parseGameMode(v, &c.GameMode) },
	},
	boolField("force-gamemode", "Put every joining player in the default game mode instead of the one their player file saved.", func(c *Config) *bool { return &c.ForceGameMode }),
	{
		key: "difficulty",
		comment: "How hard the world plays: peaceful, easy, normal or hard, or the difficulty's number. A new world is created " +
			"with it; after that the difficulty saved in the world's level.dat is the one that counts.",
		get: func(c *Config) string { return c.Difficulty },
		set: func(c *Config, v string) error { return parseDifficulty(v, &c.Difficulty) },
	},
	boolField("hardcore", "Whether a new world is hardcore: always hard, and a player who dies respawns as a spectator. After the world exists its level.dat decides.", func(c *Config) *bool { return &c.Hardcore }),
	boolField("allow-flight", "Whether players may hover in survival without being kicked for flying.", func(c *Config) *bool { return &c.AllowFlight }),
	intField("op-permission-level", "Permission level /op grants: 1 for a moderator, 2 for a gamemaster (/gamemode, /time, /give and the like), 3 for an admin (/op), 4 for the owner. Without an ops.json nobody is an operator.", func(c *Config) *int { return &c.OpPermissionLevel }, parseOpLevel),
	intField("spawn-protection", "Radius around the world spawn where players not on ops.json cannot break or place blocks. 0 turns it off; it also does nothing while ops.json is empty.", func(c *Config) *int { return &c.SpawnProtection }, clamp(0, math.MaxInt32)),
	boolField("white-list", "Only let players named in whitelist.json join.", func(c *Config) *bool { return &c.WhiteList }),
	boolField("enforce-whitelist", "While the white-list is on, kick the players already in the world who are not on it. Operators are exempt from it at login but not from the kick.", func(c *Config) *bool { return &c.EnforceWhitelist }),
	boolField("enforce-secure-profile", "Tell clients that chat messages are signed. Has no effect without online-mode.", func(c *Config) *bool { return &c.EnforceSecureProfile }),
	boolField("prevent-chat-reports", "Non-vanilla: relay player messages as system chat without signatures or reporting, and hide the unverified-chat warning.", func(c *Config) *bool { return &c.PreventChatReports }),
	boolField("accepts-transfers", "Accept clients that arrive through a server transfer.", func(c *Config) *bool { return &c.AcceptsTransfers }),
	intField("chat-spam-threshold-seconds", "Chat messages a player may send at once (one a second sustained) before being kicked for spam; 0 disables. Operators are exempt.", func(c *Config) *int { return &c.ChatSpamThresholdSeconds }, clamp(math.MinInt32, math.MaxInt32)),
	intField("command-spam-threshold-seconds", "Commands a player may send at once (one a second sustained) before being kicked for spam; 0 disables. Operators are exempt.", func(c *Config) *int { return &c.CommandSpamThresholdSeconds }, clamp(math.MinInt32, math.MaxInt32)),
	intField("player-idle-timeout", "Minutes a player may be idle before being kicked; 0 disables.", func(c *Config) *int { return &c.PlayerIdleTimeout }, parseInt),
	{
		key: "bug-report-link",
		comment: "http or https URL the client's pause-menu Server Links screen and its " +
			"crash screen show. Empty sends no Server Links packet.",
		get: func(c *Config) string { return c.BugReportLink },
		set: func(c *Config, v string) error { return parseBugReportLink(v, &c.BugReportLink) },
	},
	boolField("enable-code-of-conduct", "Show every joining client the text in the codeofconduct folder and hold it in configuration until it accepts.", func(c *Config) *bool { return &c.EnableCodeOfConduct }),
	stringField("rcon.password", "Password an RCON client has to log in with. Empty leaves RCON disabled.", func(c *Config) *string { return &c.RconPassword }, false),
	intField("rcon.port", "TCP port to listen for RCON connections on. The vanilla server's default is 25575.", func(c *Config) *int { return &c.RconPort }, parseInt),
	boolField("broadcast-rcon-to-ops", "Echo a command run over RCON to the operators as a grey [Rcon: message] line.", func(c *Config) *bool { return &c.BroadcastRconToOps }),
	boolField("broadcast-console-to-ops", "Echo the console's command feedback to the operators.", func(c *Config) *bool { return &c.BroadcastConsoleToOps }),
	intField("entity-broadcast-range-percentage", "Percentage of the default entity tracking range, 10 to 1000.", func(c *Config) *int { return &c.EntityBroadcastRangePercentage }, clamp(10, 1000)),
	intField("max-world-size", "Maximum radius of the world border in blocks, 1 to 29999984.", func(c *Config) *int { return &c.MaxWorldSize }, clamp(1, 29999984)),
	intField("max-chained-neighbor-updates", "Neighbour and shape updates one chain may run before the rest is skipped; negative is unlimited.", func(c *Config) *int { return &c.MaxChainedNeighborUpdates }, parseInt32),
	boolField("log-ips", "Write player IP addresses to the log.", func(c *Config) *bool { return &c.LogIPs }),
	intField("function-permission-level", "Permission level, 0 to 4, that data pack functions run with.", func(c *Config) *int { return &c.FunctionPermissionLevel }, parseOpLevel),
	boolField("enable-query", "Answer GS4 status queries (handshake and stats) on query.port.", func(c *Config) *bool { return &c.EnableQuery }),
	intField("query.port", "UDP port the query listener answers on, while enable-query is on. The vanilla server defaults to 25565.", func(c *Config) *int { return &c.QueryPort }, parseInt),
	boolField("sync-chunk-writes", "Flush every chunk write to disk before it counts as saved, which is what a crash cannot lose beyond the write in flight.", func(c *Config) *bool { return &c.SyncChunkWrites }),
	boolField("generate-structures", "Whether a new world's generator settings enable structures. Only a new world reads it.", func(c *Config) *bool { return &c.GenerateStructures }),
	{
		key: "region-file-compression",
		comment: "Compression chunk records are written with: deflate (the default), lz4 or none. " +
			"Records on disk keep the compression they were saved with, whatever this says.",
		get: func(c *Config) string { return c.RegionFileCompression },
		set: func(c *Config, v string) error {
			return parseRegionFileCompression(v, &c.RegionFileCompression)
		},
	},
	stringField("resource-pack", "URL of the resource pack clients are offered. Empty offers none.", func(c *Config) *string { return &c.ResourcePack }, true),
	stringField("resource-pack-id", "UUID of the resource pack. Empty derives one from the URL.", func(c *Config) *string { return &c.ResourcePackID }, true),
	stringField("resource-pack-sha1", "SHA-1 of the resource pack file, 40 hex characters.", func(c *Config) *string { return &c.ResourcePackSHA1 }, true),
	stringField("resource-pack-prompt", "JSON text component shown when a client is asked to accept the resource pack.", func(c *Config) *string { return &c.ResourcePackPrompt }, false),
	boolField("require-resource-pack", "Kick a client that declines the resource pack or fails to load it.", func(c *Config) *bool { return &c.RequireResourcePack }),
	intField("rate-limit", "Packets per second, averaged over a few seconds, above which a client is kicked. 0 turns the limit off.", func(c *Config) *int { return &c.RateLimit }, parseInt),
	boolField("prevent-proxy-connections", "Send the client's IP address to the session server when verifying a player, so a login through a proxy is refused. Needs online-mode.", func(c *Config) *bool { return &c.PreventProxyConnections }),
	{
		key: "max-tick-time",
		comment: "Milliseconds a single tick may take before the server considers itself crashed, " +
			"writes a crash report and exits. 0 or less turns the watchdog off.",
		get: func(c *Config) string { return strconv.FormatInt(c.MaxTickTime, 10) },
		set: func(c *Config, v string) error {
			n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			if err != nil {
				return fmt.Errorf("not a number: %q", v)
			}
			c.MaxTickTime = n
			return nil
		},
	},
	intField("max-tnt-per-tick", "Most primed TNT of one world that tick in one game tick; the rest wait with their fuse stopped and go on in a later tick. 0 or less is no limit. Not in vanilla.", func(c *Config) *int { return &c.MaxTNTPerTick }, parseInt),
	boolField("management-server-enabled", "Serve the Minecraft Server Management Protocol (JSON-RPC over WebSocket).", func(c *Config) *bool { return &c.ManagementServerEnabled }),
	stringField("management-server-host", "Host the management server binds to.", func(c *Config) *string { return &c.ManagementServerHost }, false),
	intField("management-server-port", "TCP port of the management server. 0 picks a free port.", func(c *Config) *int { return &c.ManagementServerPort }, parseInt),
	stringField("management-server-secret", "40 alphanumeric characters a management client authenticates with.", func(c *Config) *string { return &c.ManagementServerSecret }, false),
	boolField("management-server-tls-enabled", "Serve the management server over TLS. This server reads no keystore, so set it to false.", func(c *Config) *bool { return &c.ManagementServerTLSEnabled }),
	stringField("management-server-tls-keystore", "PKCS12 keystore for the management server's TLS. Not read by this server.", func(c *Config) *string { return &c.ManagementServerTLSKeystore }, false),
	stringField("management-server-tls-keystore-password", "Password of the management server's keystore. Not read by this server.", func(c *Config) *string { return &c.ManagementServerTLSKeystorePassword }, false),
	stringField("management-server-allowed-origins", "Comma-separated Origin values a browser management client may connect from when it sends its key in Sec-WebSocket-Protocol.", func(c *Config) *string { return &c.ManagementServerAllowedOrigins }, false),
	intField("status-heartbeat-interval", "Seconds between the management server's status heartbeats. 0 sends none.", func(c *Config) *int { return &c.StatusHeartbeatInterval }, parseInt),
}

func loadDefaults() *Config {
	c := Default()
	// vanilla: DedicatedServerProperties.whiteList defaults to true; Default() keeps false.
	c.WhiteList = true
	c.ManagementServerSecret = GenerateManagementSecret()
	return c
}

const managementSecretChars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

const managementSecretLength = 40

func GenerateManagementSecret() string {
	const limit = 256 - 256%len(managementSecretChars)
	out := make([]byte, 0, managementSecretLength)
	buf := make([]byte, managementSecretLength)
	for len(out) < managementSecretLength {
		_, _ = rand.Read(buf) // crypto/rand.Read never returns an error
		for _, b := range buf {
			if int(b) < limit && len(out) < managementSecretLength {
				out = append(out, managementSecretChars[int(b)%len(managementSecretChars)])
			}
		}
	}
	return string(out)
}

func ValidManagementSecret(s string) bool {
	if len(s) != managementSecretLength {
		return false
	}
	for i := range len(s) {
		if strings.IndexByte(managementSecretChars, s[i]) < 0 {
			return false
		}
	}
	return true
}

func Load(path string) (*Config, error) {
	cfg := loadDefaults()

	props, err := loadProperties(path)
	if errors.Is(err, fs.ErrNotExist) {
		if err := cfg.Save(path); err != nil {
			return nil, err
		}
		slog.Info("created default config", "path", path)
		return cfg, nil
	}
	if err != nil {
		return nil, err
	}

	var missing bool
	for _, f := range fields {
		value, ok := props.Get(f.key)
		if !ok {
			missing = true
			continue
		}
		if err := f.set(cfg, value); err != nil {
			slog.Warn("invalid config value, using default",
				"key", f.key, "value", value, "error", err, "default", f.get(loadDefaults()))
		}
	}

	for key, dst := range map[string]*string{
		"resource-pack-hash":           &cfg.LegacyResourcePackHash,
		"announce-player-achievements": &cfg.LegacyAnnounceAchievements,
	} {
		if v, ok := props.Get(key); ok {
			*dst = strings.TrimSpace(v)
			props.Delete(key)
			missing = true // rewrite the file without the legacy line
		}
	}

	if missing {
		if err := cfg.write(path, props); err != nil {
			return nil, err
		}
		slog.Info("added missing options to config", "path", path)
	}

	return cfg, nil
}

func (c *Config) Save(path string) error {
	props, err := loadProperties(path)
	if errors.Is(err, fs.ErrNotExist) {
		props = newProperties()
	} else if err != nil {
		return err
	}
	return c.write(path, props)
}

func (c *Config) write(path string, props *properties.Properties) error {
	props.WriteSeparator = "="

	for _, f := range fields {
		if _, _, err := props.Set(f.key, f.get(c)); err != nil {
			return fmt.Errorf("set %s: %w", f.key, err)
		}
		if f.comment != "" && len(props.GetComments(f.key)) == 0 {
			props.SetComments(f.key, []string{f.comment})
		}
	}

	var buf bytes.Buffer
	if _, err := props.WriteComment(&buf, "# ", properties.UTF8); err != nil {
		return fmt.Errorf("encode %s: %w", path, err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

func loadProperties(path string) (*properties.Properties, error) {
	loader := &properties.Loader{Encoding: properties.UTF8, DisableExpansion: true}
	props, err := loader.LoadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("load %s: %w", path, err)
	}
	return props, nil
}

func newProperties() *properties.Properties {
	props := properties.NewProperties()
	props.DisableExpansion = true
	return props
}

func (c *Config) Addr() string {
	return c.JoinAddr(c.ServerPort)
}

func (c *Config) JoinAddr(port int) string {
	host := c.ServerIP
	if len(host) >= 2 && host[0] == '[' && host[len(host)-1] == ']' {
		host = host[1 : len(host)-1]
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

func parseInt(v string, dst *int) error {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return fmt.Errorf("not a number: %q", v)
	}
	*dst = n
	return nil
}

func parseClampedInt(v string, dst *int, lo, hi int) error {
	n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 32)
	if err != nil {
		return fmt.Errorf("not a number: %q", v)
	}
	*dst = min(max(int(n), lo), hi)
	return nil
}

func parseInt32(v string, dst *int) error {
	n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 32)
	if err != nil {
		return fmt.Errorf("not a 32-bit number: %q", v)
	}
	*dst = int(n)
	return nil
}

func parseDistance(v string, dst *int) error {
	var n int
	if err := parseInt(v, &n); err != nil {
		return err
	}
	if n < MinDistance || n > MaxDistance {
		return fmt.Errorf("not between %d and %d: %q", MinDistance, MaxDistance, v)
	}
	*dst = n
	return nil
}

func parseLevelName(v string, dst *string) error {
	name := strings.TrimSpace(v)
	if name == "" {
		return errors.New("is empty")
	}
	if strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("is not a single directory name: %q", v)
	}
	if name == "." || name == ".." {
		return fmt.Errorf("does not name a directory of its own: %q", v)
	}
	*dst = name
	return nil
}

func parseBool(v string, dst *bool) error {
	*dst = strings.EqualFold(strings.TrimSpace(v), "true")
	return nil
}

func parseGameMode(v string, dst *string) error {
	names := []string{"survival", "creative", "adventure", "spectator"}
	word := strings.TrimSpace(v)
	if n, err := strconv.ParseInt(word, 10, 32); err == nil {
		id := int(n)
		if id < 0 || id >= len(names) {
			id = 0
		}
		*dst = names[id]
		return nil
	}
	for _, mode := range names {
		if strings.EqualFold(word, mode) {
			*dst = mode
			return nil
		}
	}
	return fmt.Errorf("not one of survival, creative, adventure, spectator: %q", v)
}

func parseAutoSaveTicks(v string, dst *int) error {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return fmt.Errorf("not a number: %q", v)
	}
	if n < 0 {
		return fmt.Errorf("is negative: %q", v)
	}
	*dst = n
	return nil
}

func parseDifficulty(v string, dst *string) error {
	names := []string{"peaceful", "easy", "normal", "hard"}
	word := strings.TrimSpace(v)
	if n, err := strconv.ParseInt(word, 10, 32); err == nil {
		*dst = names[((int(n)%len(names))+len(names))%len(names)]
		return nil
	}
	for _, name := range names {
		if strings.EqualFold(word, name) {
			*dst = name
			return nil
		}
	}
	return fmt.Errorf("not one of peaceful, easy, normal, hard: %q", v)
}

func parseOpLevel(v string, dst *int) error {
	return parseClampedInt(v, dst, 0, 4)
}

func parseBugReportLink(v string, dst *string) error {
	link := strings.TrimSpace(v)
	if link == "" {
		*dst = ""
		return nil
	}
	u, err := url.Parse(link)
	if err != nil {
		return fmt.Errorf("is not a URL: %q", v)
	}
	if !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
		return fmt.Errorf("URL scheme is not http or https: %q", v)
	}
	if rest := link[strings.IndexByte(link, ':')+1:]; rest == "" || rest == "//" {
		return fmt.Errorf("URL has no scheme-specific part: %q", v)
	}
	if strings.Count(link, "#") > 1 {
		return fmt.Errorf("URL has a second #: %q", v)
	}
	if strings.ContainsFunc(link, func(r rune) bool { return !javaURIBytes(r) }) {
		return fmt.Errorf("URL has a character that must be percent-encoded: %q", v)
	}
	*dst = link
	return nil
}

func javaURIBytes(r rune) bool {
	if 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' {
		return true
	}
	switch r {
	case '-', '_', '.', '!', '~', '*', '\'', '(', ')',
		';', '/', '?', ':', '@', '&', '=', '+', '$', ',',
		'#', '%', '[', ']':
		return true
	}
	return false
}

var RegionFileCompressions = []string{"deflate", "lz4", "none"}

func parseRegionFileCompression(v string, dst *string) error {
	name := strings.TrimSpace(v)
	if !slices.Contains(RegionFileCompressions, name) {
		return fmt.Errorf("not one of %s: %q", strings.Join(RegionFileCompressions, ", "), v)
	}
	*dst = name
	return nil
}
