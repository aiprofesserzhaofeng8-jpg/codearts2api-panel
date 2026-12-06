package modelmeta

import (
	_ "embed"
	"encoding/json"
)

//go:embed data/snapshot.json
var manifest []byte
var SnapshotDate = func() string {
	var m struct {
		Date string `json:"retrieved_at"`
	}
	if err := json.Unmarshal(manifest, &m); err != nil || len(m.Date) < 10 {
		panic("invalid registry manifest")
	}
	return m.Date[:10]
}()

//go:embed data/models.dev.json
var snapshotJSON []byte

// Bundled is a numeric reference for first-time offline discovery. Persisted
// references and fresh online data take precedence in the catalog caller.
var Bundled = func() *Registry {
	r, err := Parse(snapshotJSON)
	if err != nil {
		panic("invalid bundled model reference: " + err.Error())
	}
	return r
}()
