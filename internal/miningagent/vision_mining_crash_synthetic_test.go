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

type syntheticVisionMiner struct {
	fakeController
	running atomic.Bool
	starts atomic.Int32
}

func (c *syntheticVisionMiner) State(context.Context,string) (mining.State,error) {
	return mining.State{Available:true,Running:c.running.Load(),ScriptPath:`C:\synthetic\miner.bat`},nil
}
func (c *syntheticVisionMiner) Start(context.Context,mining.Request) (mining.State,error) {
	c.starts.Add(1); c.running.Store(true)
	return mining.State{Available:true,Running:true},nil
}
func (c *syntheticVisionMiner) Stop(context.Context,mining.Request) (mining.State,error) {
	c.running.Store(false); return mining.State{Available:true,Running:false},nil
}

func TestVisionStartCrashUnknownRemainsFencedSynthetic(t *testing.T) {
	for _,sideEffectOccurred:=range []bool{false,true} {
		t.Run(map[bool]string{false:"before_side_effect",true:"after_side_effect"}[sideEffectOccurred],func(t *testing.T){
			dir:=t.TempDir(); controller:=&syntheticVisionMiner{}; controller.running.Store(sideEffectOccurred)
			agent,err:=NewFencedServer(fenceTestToken,controller); if err!=nil { t.Fatal(err) }
			if err=agent.EnableDurableReceipts(dir); err!=nil { t.Fatal(err) }
			cmd:=mining.FencedCommand{Session:agent.session,Revision:11,Action:"start",Miner:mining.Request{ScriptPath:`C:\synthetic\miner.bat`,ProcessName:"synthetic.exe"}}
			digest,err:=mining.DurableStartDigest(cmd); if err!=nil { t.Fatal(err) }
			// Synthetic journal models the crash after intent persistence, without
			// executing any controller operation or claiming its physical outcome.
			if err=agent.receipts.write(mining.DurableStopReceipt{Session:cmd.Session,Revision:cmd.Revision,CommandSHA256:digest,State:"unknown"}); err!=nil { t.Fatal(err) }
			if err=agent.CloseDurableReceipts(); err!=nil { t.Fatal(err) }
			restarted,err:=NewFencedServer(fenceTestToken,controller); if err!=nil { t.Fatal(err) }
			if err=restarted.EnableDurableReceipts(dir); err!=nil { t.Fatal(err) }; defer restarted.CloseDurableReceipts()
			server:=httptest.NewServer(restarted.Handler()); defer server.Close()
			endpoint,_:=url.Parse(server.URL); client:=mining.NewClient(endpoint,fenceTestToken)
			if _,err=client.LookupDurableStart(context.Background(),cmd); !errors.Is(err,mining.ErrCommandReceiptUnknown) { t.Fatalf("lookup=%v",err) }
			session,err:=client.DurableCommandSession(context.Background()); if err!=nil { t.Fatal(err) }
			newCmd:=cmd; newCmd.Session=session.Session; newCmd.Revision++
			if _,err=client.SendDurableStart(context.Background(),newCmd); !errors.Is(err,mining.ErrCommandReceiptUnknown) || controller.starts.Load()!=0 { t.Fatalf("new start=%v calls=%d",err,controller.starts.Load()) }
		})
	}
}

func TestVisionHistoricalBarrierDoesNotProveCurrentStateSynthetic(t *testing.T) {
	controller:=&syntheticVisionMiner{}
	agent,err:=NewFencedServer(fenceTestToken,controller); if err!=nil { t.Fatal(err) }
	if err=agent.EnableDurableReceipts(t.TempDir()); err!=nil { t.Fatal(err) }; defer agent.CloseDurableReceipts()
	server:=httptest.NewServer(agent.Handler()); defer server.Close()
	endpoint,_:=url.Parse(server.URL); client:=mining.NewClient(endpoint,fenceTestToken)
	session,err:=client.DurableCommandSession(context.Background()); if err!=nil { t.Fatal(err) }
	miner:=mining.Request{ScriptPath:`C:\synthetic\miner.bat`,ProcessName:"synthetic.exe"}
	old:=mining.FencedCommand{Session:session.Session,Revision:1,Action:"barrier",Miner:miner}
	if receipt,err:=client.SendDurableObservation(context.Background(),old); err!=nil || receipt.State!="observed_stopped" { t.Fatalf("old=%+v err=%v",receipt,err) }
	if _,err=client.Fenced(context.Background(),mining.FencedCommand{Revision:2,Action:"start",Miner:miner}); err!=nil { t.Fatal(err) }
	if receipt,err:=client.LookupDurableObservation(context.Background(),old); err!=nil || receipt.State!="observed_stopped" { t.Fatalf("historical=%+v err=%v",receipt,err) }
	fresh:=old; fresh.Revision=3
	if receipt,err:=client.SendDurableObservation(context.Background(),fresh); err!=nil || receipt.State!="observed_running" { t.Fatalf("fresh=%+v err=%v",receipt,err) }
	if controller.starts.Load()!=1 { t.Fatalf("starts=%d",controller.starts.Load()) }
}
