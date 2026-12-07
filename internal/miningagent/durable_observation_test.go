package miningagent

import (
	"context"
	"errors"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"ai-access-gateway/internal/mining"
)

type durableObservationController struct { fakeController; running atomic.Bool; observations atomic.Int32 }
func (c *durableObservationController) State(context.Context,string) (mining.State,error) { c.observations.Add(1); return mining.State{Available:true,Running:c.running.Load(),ScriptPath:`C:\synthetic\miner.bat`},nil }

func TestDurableObservationIsHistoricalSynthetic(t *testing.T) {
	controller := &durableObservationController{}; controller.running.Store(true)
	agent, err := NewFencedServer(fenceTestToken,controller); if err != nil { t.Fatal(err) }
	if err = agent.EnableDurableReceipts(t.TempDir()); err != nil { t.Fatal(err) }; defer agent.CloseDurableReceipts()
	server := httptest.NewServer(agent.Handler()); defer server.Close()
	endpoint,_ := url.Parse(server.URL); client := mining.NewClient(endpoint,fenceTestToken)
	session,err := client.DurableCommandSession(context.Background()); if err != nil { t.Fatal(err) }
	cmd := mining.FencedCommand{Session:session.Session,Revision:1,Action:"barrier",Miner:mining.Request{ScriptPath:`C:\synthetic\miner.bat`,ProcessName:"synthetic.exe"}}
	first,err := client.SendDurableObservation(context.Background(),cmd)
	if err != nil || first.State != "observed_running" || controller.observations.Load()!=1 { t.Fatalf("first=%+v err=%v",first,err) }
	controller.running.Store(false)
	replay,err := client.SendDurableObservation(context.Background(),cmd)
	if err != nil || replay.State != "observed_running" || controller.observations.Load()!=1 { t.Fatalf("replay=%+v err=%v",replay,err) }
	cmd.Revision++
	current,err := client.SendDurableObservation(context.Background(),cmd)
	if err != nil || current.State != "observed_stopped" || controller.observations.Load()!=2 { t.Fatalf("current=%+v err=%v",current,err) }
}

func TestDurableObservationRejectsUnownedRunningSynthetic(t *testing.T) {
	agent,err:=NewFencedServer(fenceTestToken,&fakeController{}); if err!=nil { t.Fatal(err) }
	if err=agent.EnableDurableReceipts(t.TempDir()); err!=nil { t.Fatal(err) }; defer agent.CloseDurableReceipts()
	server:=httptest.NewServer(agent.Handler()); defer server.Close()
	endpoint,_:=url.Parse(server.URL); client:=mining.NewClient(endpoint,fenceTestToken)
	session,err:=client.DurableCommandSession(context.Background()); if err!=nil { t.Fatal(err) }
	cmd:=mining.FencedCommand{Session:session.Session,Revision:1,Action:"barrier",Miner:mining.Request{ScriptPath:`C:\synthetic\miner.bat`,ProcessName:"synthetic.exe"}}
	if _,err=client.SendDurableObservation(context.Background(),cmd); !errors.Is(err,mining.ErrCommandReceiptUnknown) { t.Fatalf("unowned observation=%v",err) }
}
