package main

// livemap.go starts the Live Map page and the API recon-mod, the DayZ
// server-side mod (github.com/MowMdown/ReCON-Mod), talks to.

import (
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"time"

	"github.com/MowMdown/ReCON/internal/battleye"

	"github.com/MowMdown/ReCON/internal/game"
	"github.com/MowMdown/ReCON/internal/livemap"
	"github.com/MowMdown/ReCON/internal/store"
	"github.com/MowMdown/ReCON/internal/web"
)

func init() {
	addonStarters = append(addonStarters, func(db *store.Database) {
		err := livemap.Start(livemap.Host{
			DB: db.DB,
			RCONPassword: func() string {
				_, pw := game.Target()
				return pw
			},
			SaveSteamID: db.SetSteamID,
			AddRoute:    web.AddRoute,
			AddNavLink: func(key, label, href string) {
				web.AddNavLink(web.NavLink{Key: key, Label: label, Href: href, Icon: "map-trifold"})
			},
			AddQuiet:    web.AddQuiet,
			Page:        web.AddonPage,
			SetGameDate: web.SetGameDate,
			DataDir:     filepath.Dir(environmentOrDefault("DB_PATH", "/data/players.db")),
			Kick: func(guid, reason string) error {
				p, ok := game.PlayerByGUID(guid)
				if !ok {
					return errors.New("they aren't online")
				}
				_, acked, err := game.Run(fmt.Sprintf("kick %d %s", p.ID, battleye.CleanReason(reason)), 1500*time.Millisecond, false, "pve")
				if err == nil && !acked {
					err = errors.New("the kick wasn't acknowledged")
				}
				return err
			},
			Ban: func(guid, name string, minutes int, reason string) error {
				p, online := game.PlayerByGUID(guid)
				if !online {
					p = battleye.Player{GUID: guid, Name: name}
				}
				if res := game.BanGUID(p, online, minutes, battleye.CleanReason(reason), "pve"); res.Error != "" {
					return errors.New(res.Error)
				}
				return nil
			},
		})
		if err != nil {
			log.Printf("the Live Map isn't available: %v", err) // ReCON runs on without it
			return
		}
		log.Printf("the Live Map page is at /live")
	})
}
