// reasoning-enable applies the accepted exact-source reasoning contracts offline.
// Stop the service and back up the data directory before using this command.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"sort"

	"codearts2api/internal/app"
	"codearts2api/internal/catalog"
	"codearts2api/internal/config"
	"codearts2api/internal/provider"
	"codearts2api/internal/storage"
)

func main() {
	path := flag.String("data", "", "Stopped service state path")
	sources := flag.String("sources", "", "Accepted reasoning_sources.json")
	offline := flag.Bool("offline", false, "Confirm exclusive offline access and an existing backup")
	check := flag.Bool("check", false, "Validate settings without saving")
	flag.Parse()
	if *path == "" || *sources == "" || !*offline {
		log.Fatal("-data, -sources and -offline are required")
	}
	raw, err := os.ReadFile(*sources)
	if err != nil {
		log.Fatal(err)
	}
	accepted := map[string][]string{}
	if err = json.Unmarshal(raw, &accepted); err != nil {
		log.Fatal(err)
	}
	if len(accepted) != 52 {
		log.Fatal("expected the accepted 52-source inventory")
	}
	st, err := storage.Open(*path)
	if err != nil {
		log.Fatal(err)
	}
	srv, err := app.Build(st)
	if err != nil {
		log.Fatal(err)
	}
	policies := srv.ModelPolicies.All()
	ids := []string{}
	for id, levels := range accepted {
		cap := provider.VerifiedReasoning(id)
		if cap == nil {
			log.Fatal("source has no executable contract: ", id)
		}
		for _, level := range levels {
			if !cap.Supports(provider.ReasoningIntent{Present: true, Protocol: provider.ChatProtocol, Effort: level}) {
				log.Fatal("source contract differs: ", id)
			}
		}
		p, ok := policies[id]
		if !ok {
			model, found := srv.Reg.ResolveRaw(id)
			if !found {
				platform, scope, upstream := provider.ParseModel(id)
				model = provider.Model{ID: id, Name: upstream, Provider: platform, Scope: scope, Source: "accepted_reasoning_source"}
			}
			p, ok = catalog.RecommendClientPolicy(model)
		}
		if !ok {
			log.Fatal("source has no client limits: ", id)
		}
		p.ReasoningPolicy.Mode = "validated"
		if err := config.ValidateReasoningSources(p.ReasoningPolicy, []string{id}); err != nil {
			log.Fatal(err)
		}
		policies[id] = p
		ids = append(ids, id)
	}
	type change struct {
		model  config.UnifiedModel
		policy config.ModelPolicy
	}
	shared := []change{}
	skipped := []string{}
	snap := st.UnifiedSnapshot()
	for _, m := range snap.Models {
		if !m.Enabled {
			continue
		}
		compatible := false
		sourceIDs := []string{}
		for _, src := range m.Sources {
			if src.Enabled {
				sourceIDs = append(sourceIDs, src.ID)
				compatible = compatible || accepted[config.RawSource(src.ID)] != nil
			}
		}
		if !compatible {
			continue
		}
		lookup := func(id string) (config.ModelPolicy, bool) {
			id = config.RawSource(id)
			if p, ok := policies[id]; ok {
				return p, true
			}
			model, ok := srv.Reg.ResolveRaw(id)
			if !ok {
				return config.ModelPolicy{}, false
			}
			return catalog.RecommendClientPolicy(model)
		}
		p, ok := snap.Policies[config.UnifiedPolicyKey(m.ID)]
		if !ok {
			p, ok = config.CommonModelPolicy(sourceIDs, lookup)
			p.DisableSummaryThinking = false // Public policies cannot use native summary hooks.
		}
		if !ok {
			skipped = append(skipped, m.Name)
			continue
		}
		p.ReasoningPolicy.Mode = "validated"
		if err := config.ValidateUnifiedPolicy(p, m.Sources, lookup); err != nil {
			log.Fatal(m.Name, ": ", err)
		}
		if err := config.ValidateReasoningSources(p.ReasoningPolicy, sourceIDs); err != nil {
			log.Fatal(m.Name, ": ", err)
		}
		shared = append(shared, change{m, p})
	}
	// Validate every planned change before the first settings save.
	for id, p := range policies {
		if accepted[id] != nil {
			if err := p.Validate(); err != nil {
				log.Fatal(id, ": ", err)
			}
		}
	}
	sort.Strings(ids)
	if *check {
		if err := json.NewEncoder(os.Stdout).Encode(map[string]any{"planned_sources": len(ids), "planned_shared": len(shared), "skipped_shared_missing_limits": skipped}); err != nil {
			log.Fatal(err)
		}
		return
	}

	for _, id := range ids {
		if err = st.SetModelPolicyAndSave(id, policies[id]); err != nil {
			log.Fatal(id, ": ", err)
		}
	}
	for _, c := range shared {
		current := st.UnifiedSnapshot()
		if _, err = st.SaveUnifiedModel(c.model, &c.policy, c.model.Revision, current.Revision, policies); err != nil {
			log.Fatal(c.model.Name, ": ", err)
		}
	}
	if err = st.Save(); err != nil {
		log.Fatal(err)
	}
	report := map[string]any{"enabled_sources": ids, "enabled_shared": len(shared), "skipped_shared_missing_limits": skipped, "schema": storage.StateVersion}
	if err = json.NewEncoder(os.Stdout).Encode(report); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
