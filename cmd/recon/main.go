// Command recon is a web panel and command-line tool for a DayZ server's
// BattlEye RCON.
//
// With no arguments it serves the web GUI (LISTEN_ADDR, default :8080). With
// arguments it is a command-line RCON tool:
//
//	recon players           run one command and print the reply
//	recon kickall [reason]  kick everyone
//	recon -i                interactive console
//
// Settings come from the environment: RCON_HOST, RCON_PORT, RCON_PASSWORD,
// DATA_DIR, LISTEN_ADDR, TZ, the STEAM_* and MAXMIND_* variables and GEOIP_DIR
// (see the README).
package main

import (
	"context"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/MowMdown/ReCON/internal/battleye"
	"github.com/MowMdown/ReCON/internal/datadir"
	"github.com/MowMdown/ReCON/internal/flows"
	"github.com/MowMdown/ReCON/internal/game"
	"github.com/MowMdown/ReCON/internal/geoip"
	"github.com/MowMdown/ReCON/internal/modbundle"
	"github.com/MowMdown/ReCON/internal/serverinfo"
	"github.com/MowMdown/ReCON/internal/steam"
	"github.com/MowMdown/ReCON/internal/store"
	"github.com/MowMdown/ReCON/internal/web"
)

// environmentOrDefault returns the value of the environment variable `key`,
// or `def` when the variable is unset or empty.
func environmentOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// dataDirectory is ReCON's data folder: DATA_DIR; else the folder of an
// older DB_PATH (<folder>/players.db); else /data in the image (or wherever
// /data exists), or data next to the program (a release download).
func dataDirectory() string {
	if d := os.Getenv("DATA_DIR"); d != "" {
		return d
	}
	if p := os.Getenv("DB_PATH"); p != "" {
		log.Printf("DB_PATH is replaced by DATA_DIR: using %s as the data folder", filepath.Dir(p))
		return filepath.Dir(p)
	}
	if fi, err := os.Stat("/data"); err == nil && fi.IsDir() {
		return "/data"
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Join(filepath.Dir(exe), "data")
		if err := os.MkdirAll(dir, 0o755); err == nil {
			return dir
		}
	}
	return "/data"
}

// moveDatabases moves what older versions kept at the top of the data
// folder: players.db (with SQLite's -wal and -shm) and the GeoLite2
// databases into databases/, steam2guid tables into steamtables/.
func moveDatabases(dir string) {
	db := filepath.Join(dir, "databases")
	if datadir.Move(filepath.Join(dir, "players.db"), filepath.Join(db, "players.db")) {
		for _, n := range []string{"players.db-wal", "players.db-shm"} {
			datadir.Move(filepath.Join(dir, n), filepath.Join(db, n))
		}
	}
	for _, n := range []string{geoip.FileName, "GeoLite2-Country.mmdb"} { // and the one older versions downloaded
		datadir.Move(filepath.Join(dir, n), filepath.Join(db, n))
	}
	tables, _ := filepath.Glob(filepath.Join(dir, "steam2guid-*.bin"))
	for _, p := range tables {
		datadir.Move(p, filepath.Join(dir, "steamtables", filepath.Base(p)))
	}
}

// main wires everything together:
//  1. Opens the player database (databases/players.db in the data folder:
//     DATA_DIR, default /data, or data next to the program outside the
//     image) and hands it to every package that uses it.
//  2. Works out where the game server's RCON is: the environment's
//     RCON_HOST, RCON_PORT and RCON_PASSWORD (game.Settings).
//  3. If command-line args were given, runs CLI mode and returns.
//  4. Otherwise runs as a server: clears stale sessions, prepares the flows
//     table, starts the player tracker, the chat recorder, the flow
//     scheduler, the server watch, the GeoIP database (country flags) and
//     the Steam query poller (Server Info), and serves HTTP forever.
func main() {
	dataDir := dataDirectory()
	os.Setenv("DATA_DIR", dataDir) // so every package finds the same data folder
	moveDatabases(dataDir)
	if err := os.MkdirAll(filepath.Join(dataDir, "databases"), 0o755); err != nil {
		log.Fatalf("failed to create the databases folder: %v", err)
	}
	db, err := store.OpenPlayerDatabase(filepath.Join(dataDir, "databases", "players.db"))
	if err != nil {
		log.Fatalf("failed to initialize database: %v", err)
	}
	game.SetDatabase(db)
	flows.SetDatabase(db)
	steam.SetDatabase(db)
	serverinfo.SetDatabase(db)
	web.SetDatabase(db)

	address, password := game.Settings{}.Effective()
	game.SetTarget(address, password)

	// CLI mode: `prog kickall ...`, `prog -i`, `prog players`, etc.
	if len(os.Args) > 1 {
		if password == "" {
			log.Fatal(battleye.ErrNoPassword)
		}
		runCommandLine(os.Args[1:])
		return
	}
	// The recon-mod this ReCON needs, into the data folder for the admin to
	// copy to the game server (from the image, or a release download's @ReCON).
	if written, v, err := modbundle.Install(modbundle.BundleDir(), dataDir); err != nil {
		log.Printf("writing recon-mod to %s: %v", filepath.Join(dataDir, "@ReCON"), err)
	} else if written {
		log.Printf("wrote recon-mod %s to %s: copy it to the game server", v, filepath.Join(dataDir, "@ReCON"))
	}
	// The web pages still start without a password, so one can be entered
	// in RCON Settings; until then every RCON call fails with ErrNoPassword.
	if password == "" {
		log.Printf("rcon: %v", battleye.ErrNoPassword)
	}

	// Drop sessions left open by a previous run so restart gaps aren't counted as playtime.
	if err := db.ClearActiveSessions(); err != nil {
		log.Printf("failed to clear stale sessions: %v", err)
	}
	if err := flows.Init(); err != nil {
		log.Fatalf("failed to initialize flows: %v", err)
	}
	flows.StartScheduler()   // runs enabled flows on their cron schedule
	flows.StartChatWatcher() // chat commands and Player message flows

	// The player tracker hands players who finished joining to the join
	// flows, and every new session to the SteamID lookup.
	game.SetPlayerHooks(flows.StartJoinFlows, steam.PlayerJoined)
	game.StartChatRecorder()                                              // chat history from the console log
	game.StartTracker()                                                   // sessions from the console log
	game.RefreshBanExpiry()                                               // when the next timed ban runs out
	game.StartWatch()                                                     // keeps RCON logged in, polls players and bans
	geoip.Start(geoip.ConfigFromEnv(filepath.Join(dataDir, "databases"))) // country flags next to IPs
	// The Steam query goes to the same host as RCON, whatever RCON Settings
	// say now.
	serverinfo.SetHostSource(func() string {
		addr, _ := game.Target()
		if host, _, err := net.SplitHostPort(addr); err == nil {
			return host
		}
		return addr
	})
	serverinfo.Start(serverinfo.ConfigFromEnv()) // the Server Info page: Steam query, uptime, mod updates
	startAddons(db)                              // the add-ons: the Live Map (livemap.go)

	addr := environmentOrDefault("LISTEN_ADDR", ":8080")
	log.Printf("listening on %s -> RCON %s", addr, address)
	// On a stop (docker stop sends SIGTERM; Ctrl-C is SIGINT) the web server
	// finishes what it is doing, then the database closes, which folds the
	// -wal file back into players.db, so a stopped ReCON leaves one file.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := web.Serve(ctx, addr); err != nil {
		log.Fatal(err)
	}
	log.Printf("stopping: closing the database")
	if err := db.Close(); err != nil {
		log.Printf("closing the database: %v", err)
	}
}
