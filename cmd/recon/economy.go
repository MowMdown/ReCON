package main

import (
	"log"

	"github.com/MowMdown/ReCON/internal/economy"
	"github.com/MowMdown/ReCON/internal/livemap"
	"github.com/MowMdown/ReCON/internal/store"
	"github.com/MowMdown/ReCON/internal/web"
)

func init() {
	addonStarters = append(addonStarters, func(db *store.Database) {
		err := economy.Start(economy.Host{
			DB:       db.DB,
			AddRoute: web.AddRoute,
			AddNavLink: func(key, label, href string) {
				web.AddNavLink(web.NavLink{Key: key, Label: label, Href: href, Icon: "database"})
			},
			AddQuiet: web.AddQuiet,
			Page:     web.AddonPage,
			QueueMissionWrites: func(files []economy.MissionWrite) ([]int, error) {
				writes := make([]livemap.MissionWrite, 0, len(files))
				for _, file := range files {
					writes = append(writes, livemap.MissionWrite{Name: file.Name, Text: file.Text})
				}
				return livemap.QueueMissionWrites(writes)
			},
			MissionWriteStatuses: func(ids []int) []economy.MissionWriteResult {
				results := livemap.MissionWriteStatuses(ids)
				out := make([]economy.MissionWriteResult, 0, len(results))
				for _, result := range results {
					out = append(out, economy.MissionWriteResult{ID: result.ID, OK: result.OK, Error: result.Error})
				}
				return out
			},
			OnMissionWritten: func(fn func(economy.MissionWrite, economy.MissionWriteResult)) {
				livemap.OnMissionWritten(func(w livemap.MissionWrite, r livemap.MissionWriteResult) {
					fn(economy.MissionWrite{Name: w.Name, Text: w.Text}, economy.MissionWriteResult{ID: r.ID, OK: r.OK, Error: r.Error})
				})
			},
		})
		if err != nil {
			log.Printf("the Economy page isn't available: %v", err) // ReCON runs on without it
			return
		}
		log.Printf("the Economy page is at /economy")
	})
}
