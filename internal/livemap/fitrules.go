package livemap

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// fitRulesFile is the item list with its fit rules as the mod last sent it,
// in the data folder: what fits where is known before the mod connects.
const fitRulesFile = "fitrules.json"

type fitRules struct {
	Items []CatalogItem `json:"items"`
	Slots []SlotName    `json:"slots"`
}

// saveFitRules writes the item list and slot names to fitrules.json
// (nothing when there is no data folder).
func saveFitRules(items []CatalogItem, slots []SlotName) error {
	if dataDir == "" {
		return nil
	}
	b, err := json.Marshal(fitRules{Items: items, Slots: slots})
	if err != nil {
		return err
	}
	path := filepath.Join(dataDir, fitRulesFile)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// loadFitRules reads fitrules.json; ok false when there is none (or it
// can't be read).
func loadFitRules() (items []CatalogItem, slots []SlotName, ok bool) {
	if dataDir == "" {
		return nil, nil, false
	}
	b, err := os.ReadFile(filepath.Join(dataDir, fitRulesFile))
	if err != nil {
		return nil, nil, false
	}
	var f fitRules
	if json.Unmarshal(b, &f) != nil || len(f.Items) == 0 {
		return nil, nil, false
	}
	if f.Slots == nil {
		f.Slots = []SlotName{}
	}
	return f.Items, f.Slots, true
}
