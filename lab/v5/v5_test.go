package main

import (
    "math"
    "strings"
    "testing"
    "time"
)

func TestOracle(t *testing.T){
    got:=expectedReports()
    if len(got)!=24||got[reportKey{3,31}]!=(reportRow{3,31,30500,91500,1416385500}){
        t.Fatalf("unexpected fixture result %+v",got[reportKey{3,31}])
    }
    for k,v:=range got{
        if k.Days==7&&v.SaleRows>=got[reportKey{k.Category,31}].SaleRows{t.Fatal("short report not smaller")}
    }
}
func TestConfigurationAndModel(t *testing.T){
    if validConfig(configuration{"aggregate",64})||validConfig(configuration{"other",2}){t.Fatal("unbounded configuration")}
    m:=model{Version:version}
    for _,class:=range profiles{
        p:=profileModel{Class:class}
        for _,cfg:=range candidates{
            v:=candidate{Config:cfg,Runs:2,Valid:2,MeanWh:.02,Eligible:true}
            if cfg==(configuration{"rollup",4}){v.MeanWh=.01}
            if cfg==(configuration{"rollup",2}){v.MeanWh=.005;v.Misses=1;v.Eligible=false}
            p.Candidates=append(p.Candidates,v)
        }
        p.Preferred,p.Reason=choose(p.Candidates)
        if p.Preferred!=(configuration{"rollup",4}){t.Fatal(p.Preferred)}
        m.Profiles=append(m.Profiles,p)
    }
    m.BestAggregate=bestStatic(m.Profiles,"aggregate")
    m.BestRollup=bestStatic(m.Profiles,"rollup")
    if m.BestAggregate!=baseline||m.BestRollup!=(configuration{"rollup",4}){t.Fatal("wrong static selection")}
    if err:=validateModel(&m);err!=nil{t.Fatal(err)}
    m.Profiles[0].Preferred=baseline
    if validateModel(&m)==nil{t.Fatal("accepted tampered preference")}
}
func TestBaselineFallback(t *testing.T){
    cs:=make([]candidate,6)
    for i,c:=range candidates{cs[i]=candidate{Config:c,Runs:2,Valid:2,MeanWh:.02,Eligible:true}}
    cs[0].MeanWh=.0199
    got,_:=choose(cs);if got!=baseline{t.Fatal("too-small margin")}
    cs[0].MeanWh=.01;cs[2].Eligible=false
    got,_=choose(cs);if got!=baseline{t.Fatal("invalid baseline")}
}
func TestMatchedComparison(t *testing.T){
    a,b:=.02,.01
    blocks:=map[int]map[string]observation{}
    for i:=1;i<=blockCount;i++{
        blocks[i]=map[string]observation{
            "base":{Modes:[]string{"aggregate_8"},Energy:powerEstimate{Valid:true,EstimatedCPUWh:&a}},
            "alt":{Modes:[]string{"rollup_4"},Energy:powerEstimate{Valid:true,EstimatedCPUWh:&b}},
        }
    }
    c:=compare(blocks,"base","alt")
    if !favorable(c)||c.Reduction==nil||math.Abs(*c.Reduction-50)>1e-8{t.Fatalf("%+v",c)}
    for _,block:=range blocks{v:=block["alt"];v.Modes=[]string{"aggregate_8"};block["alt"]=v}
    if favorable(compare(blocks,"base","alt")){t.Fatal("identical policy credited")}
    v:=blocks[1]["alt"];v.Misses=1;blocks[1]["alt"]=v
    if compare(blocks,"base","alt").Reduction!=nil{t.Fatal("incomplete pair credited")}
}
func TestPowerIntegration(t *testing.T){
    start:=time.Date(2026,12,20,0,0,0,0,time.UTC)
    var samples []powerSample
    for i:=1;i<=20;i++{samples=append(samples,powerSample{End:start.Add(time.Duration(i)*time.Second),Duration:time.Second,Milliwatts:3600})}
    e:=estimate(samples,evaluation{"base",trial{Start:start,End:start.Add(20*time.Second)}})
    if !e.Valid||e.EstimatedCPUWh==nil||math.Abs(*e.EstimatedCPUWh-.02)>1e-9{t.Fatalf("%+v",e)}
    if estimate(samples[:10],evaluation{"base",trial{Start:start,End:start.Add(20*time.Second)}}).Valid{t.Fatal("partial coverage accepted")}
    log:="*** Sampled system activity (Sun Dec 20 12:00:01 2026 +0700) (1000.00ms elapsed) ***\nCPU Power: 3600 mW\n"
    p,err:=parsePower(strings.NewReader(log),time.UTC)
    if err!=nil||len(p)!=1||p[0].Milliwatts!=3600{t.Fatalf("%v %v",p,err)}
}
func TestMixedProfiles(t *testing.T){
    for i:=1;i<=blockCount;i++{v,err:=classesFor("mixed",i);if err!=nil||len(v)!=4{t.Fatal(v,err)};for _,c:=range v{if !validClass(c){t.Fatal(c)}}}
    if _,err:=classesFor("mixed",11);err==nil{t.Fatal("invalid block accepted")}
}
