package miningagent

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"

	"ai-access-gateway/internal/mining"
)

type durableStartController struct { fakeController; calls atomic.Int32; fail bool }
func (c *durableStartController) Start(context.Context, mining.Request) (mining.State, error) {
	c.calls.Add(1)
	if c.fail { return mining.State{}, errors.New("synthetic unconfirmed start") }
	return mining.State{Available:true, Running:true}, nil
}

func TestDurableStartLostResponseSynthetic(t *testing.T) {
	controller:=&durableStartController{}
	agent,err:=NewFencedServer(fenceTestToken,controller); if err!=nil { t.Fatal(err) }
	if err=agent.EnableDurableReceipts(t.TempDir()); err!=nil { t.Fatal(err) }; defer agent.CloseDurableReceipts()
	handler:=agent.Handler()
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.URL.Path=="/v3/start" { recorder:=httptest.NewRecorder(); handler.ServeHTTP(recorder,r); conn,_,err:=w.(http.Hijacker).Hijack(); if err==nil { _=conn.Close() }; return }
		handler.ServeHTTP(w,r)
	})); defer server.Close()
	endpoint,_:=url.Parse(server.URL); client:=mining.NewClient(endpoint,fenceTestToken)
	session,err:=client.DurableCommandSession(context.Background()); if err!=nil { t.Fatal(err) }
	cmd:=mining.FencedCommand{Session:session.Session,Revision:1,Action:"start",Miner:mining.Request{ScriptPath:`C:\synthetic\miner.bat`,ProcessName:"synthetic.exe"}}
	if _,err=client.SendDurableStart(context.Background(),cmd); !errors.Is(err,mining.ErrCommandReceiptUnknown) { t.Fatalf("lost response=%v",err) }
	receipt,err:=client.LookupDurableStart(context.Background(),cmd)
	if err!=nil || receipt.State!="started" || controller.calls.Load()!=1 { t.Fatalf("receipt=%+v calls=%d err=%v",receipt,controller.calls.Load(),err) }
}

func TestDurableStartSynthetic(t *testing.T) {
	for _, fail := range []bool{false,true} {
		t.Run(map[bool]string{false:"started",true:"unknown"}[fail], func(t *testing.T) {
			dir := t.TempDir(); controller := &durableStartController{fail:fail}
			agent, err := NewFencedServer(fenceTestToken,controller); if err != nil { t.Fatal(err) }
			if err = agent.EnableDurableReceipts(dir); err != nil { t.Fatal(err) }
			server := httptest.NewServer(agent.Handler()); endpoint, _ := url.Parse(server.URL)
			client := mining.NewClient(endpoint,fenceTestToken)
			session, err := client.DurableCommandSession(context.Background()); if err != nil { t.Fatal(err) }
			cmd := mining.FencedCommand{Session:session.Session, Revision:17, Action:"start", Miner:mining.Request{ScriptPath:`C:\synthetic\miner.bat`, ProcessName:"synthetic.exe"}}
			var wg sync.WaitGroup; results := make(chan error,2)
			for i:=0;i<2;i++ { wg.Add(1); go func(){ defer wg.Done(); _, err := client.SendDurableStart(context.Background(),cmd); results <- err }() }
			wg.Wait(); close(results)
			for err := range results { if fail && !errors.Is(err,mining.ErrCommandReceiptUnknown) || !fail && err != nil { t.Fatalf("start error=%v",err) } }
			if controller.calls.Load()!=1 { t.Fatalf("start calls=%d",controller.calls.Load()) }
			changed := cmd; changed.Miner.ScriptPath = `C:\synthetic\other.bat`
			if _, err := client.LookupDurableStart(context.Background(),changed); !errors.Is(err,mining.ErrCommandReceiptUnknown) { t.Fatalf("changed identity=%v",err) }
			server.Close(); if err := agent.CloseDurableReceipts(); err != nil { t.Fatal(err) }
			replacement := &durableStartController{}
			agent2, _ := NewFencedServer(fenceTestToken,replacement); if err := agent2.EnableDurableReceipts(dir); err != nil { t.Fatal(err) }; defer agent2.CloseDurableReceipts()
			server2 := httptest.NewServer(agent2.Handler()); defer server2.Close()
			endpoint2, _ := url.Parse(server2.URL); client2 := mining.NewClient(endpoint2,fenceTestToken)
			receipt, err := client2.LookupDurableStart(context.Background(),cmd)
			if fail && !errors.Is(err,mining.ErrCommandReceiptUnknown) || !fail && (err != nil || receipt.State != "started") { t.Fatalf("restart receipt=%+v err=%v",receipt,err) }
			if _, err := client2.SendDurableStart(context.Background(),cmd); !errors.Is(err,mining.ErrCommandReceiptUnknown) || replacement.calls.Load()!=0 { t.Fatalf("old session replay=%v calls=%d",err,replacement.calls.Load()) }
			if fail {
				newSession, err := client2.DurableCommandSession(context.Background()); if err != nil { t.Fatal(err) }
				newCmd := cmd; newCmd.Session = newSession.Session; newCmd.Revision++
				if _, err := client2.SendDurableStart(context.Background(),newCmd); !errors.Is(err,mining.ErrCommandReceiptUnknown) || replacement.calls.Load()!=0 { t.Fatalf("unknown start=%v calls=%d",err,replacement.calls.Load()) }
			}
		})
	}
}
