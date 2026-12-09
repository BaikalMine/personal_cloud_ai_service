package gateway

import (
	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/mining"
	"errors"
	"testing"
)

func TestOrdinaryMiningResume(t *testing.T) {
	lease := domain.QuickGenerationMiningLease{ID: "a", MinerID: 7, ScriptPath: `C:\mine.bat`, ProcessName: "miner"}
	state := mining.State{Available: true, Running: true, ScriptPath: "c:/mine.bat", ProcessName: "MINER"}
	profile := MinerView{Miner: domain.Miner{ID: 7, Enabled: true, ScriptPath: lease.ScriptPath, ProcessName: lease.ProcessName}, State: state}
	idle := MiningOverview{Available: true, InventoryKnown: true, Miners: []MinerView{profile}}
	running := idle
	running.Active = &profile
	running.Running = true
	t.Run("crash-restart-and-late-exact-observation", func(t *testing.T) {
		persisted := false
		sends := 0
		claim := func() (bool, error) {
			if persisted {
				return false, nil
			}
			persisted = true
			return true, nil
		}
		start := func() (mining.State, error) { sends++; return state, errors.New("lost response") }
		ready := func() bool { return true }
		if reconcileMiningResume(lease, idle, ready, claim, start) {
			t.Fatal("uncertain accepted")
		}
		if reconcileMiningResume(lease, idle, ready, claim, start) {
			t.Fatal("stale caller completed")
		}
		reloaded := lease
		reloaded.ResumeStartClaimed = persisted
		if reconcileMiningResume(reloaded, idle, ready, claim, start) {
			t.Fatal("idle is not rejection")
		}
		if !reconcileMiningResume(reloaded, running, ready, claim, start) || sends != 1 {
			t.Fatalf("sends=%d", sends)
		}
	})
	for _, name := range []string{"wrong-id", "wrong-script", "wrong-process", "external", "no-inventory", "unavailable-state", "exact"} {
		t.Run(name, func(t *testing.T) {
			obs := running
			m := profile
			obs.Active = &m
			switch name {
			case "wrong-id":
				m.ID++
			case "wrong-script":
				m.State.ScriptPath = "other"
			case "wrong-process":
				m.State.ProcessName = "other"
			case "external":
				obs.Active = nil
			case "no-inventory":
				obs.InventoryKnown = false
			case "unavailable-state":
				m.State.Available = false
			}
			fatal := func() bool { t.Fatal("unexpected admission or send"); return false }
			got := reconcileMiningResume(lease, obs, fatal, func() (bool, error) { return fatal(), nil }, func() (mining.State, error) { fatal(); return state, nil })
			if got != (name == "exact") {
				t.Fatal(got)
			}
		})
	}
	for _, name := range []string{"confirmed", "wrong-reply", "not-running", "claim-lost", "claim-error", "gpu-busy", "disabled"} {
		t.Run(name, func(t *testing.T) {
			obs := idle
			m := profile
			m.Enabled = name != "disabled"
			obs.Miners = []MinerView{m}
			sent := 0
			got := reconcileMiningResume(lease, obs, func() bool { return name != "gpu-busy" }, func() (bool, error) {
				if name == "claim-error" {
					return false, errors.New("database")
				}
				return name != "claim-lost", nil
			}, func() (mining.State, error) {
				sent++
				r := state
				if name == "wrong-reply" {
					r.ScriptPath = "other"
				}
				if name == "not-running" {
					r.Running = false
				}
				return r, nil
			})
			wantSend := name == "confirmed" || name == "wrong-reply" || name == "not-running"
			if (sent == 1) != wantSend || got != (name == "confirmed") {
				t.Fatalf("sent=%d complete=%t", sent, got)
			}
		})
	}
}
