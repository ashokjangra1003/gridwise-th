package main

import (
    "math"
    "strings"
    "testing"
    "time"
)
func TestFixtureOracle(t *testing.T){
    // Product 1: independently check selected rows and sums.
    p:=expected(1)
    if p.ID!=1||p.PriceCents!=1037||p.Category!=1||p.Name!="Product 1"||p.Units!=183||p.RevenueCents!=180601{t.Fatalf("bad product %+v",p)}
}
func TestLRUEvicts(t *testing.T){
    c:=newLRU(2);c.put(1,expected(1));c.put(2,expected(2));_,_=c.get(1);c.put(3,expected(3))
    if _,ok:=c.get(2);ok{t.Fatal("not evicted")}
    if v,ok:=c.get(1);!ok||v!=expected(1){t.Fatal("cached data differs")}
    if c.order.Len()!=2{t.Fatal("capacity exceeded")}
}
func TestTraceBounds(t *testing.T){
    for b:=1;b<=blockCount;b++{
        c,err:=classesFor("mixed",b);if err!=nil||len(c)!=waveCount{t.Fatal("trace invalid")}
        for w,class:=range c{
            for i:=0;i<requestsPerWave;i++{
                id:=productID(class,w,i);if id<1||id>productCount{t.Fatal("invalid id")}
            }
        }
    }
}
func TestPolicyTrainingGuardrail(t *testing.T){
    rows:=[]candidate{{Mode:"direct",MeanWh:2,Eligible:true},{Mode:"cache",MeanWh:1,Eligible:true}}
    if p,_:=choose(rows);p!="cache"{t.Fatal("cache should win")}
    rows[1].Eligible=false
    if p,_:=choose(rows);p!="direct"{t.Fatal("infeasible cache selected")}
}
func TestEnergyMathAndIncompletePairs(t *testing.T){
    p:=[]pair{{1,.8},{2,1.6}}
    v,err:=reduction(p);if err!=nil||math.Abs(v-20)>1e-8{t.Fatalf("reduction %v %v",v,err)}
    lo,hi,err:=bootstrap(p);if err!=nil||math.Abs(lo-20)>1e-8||math.Abs(hi-20)>1e-8{t.Fatal("bootstrap")}
    x:=compare(map[int]map[string]observation{},"direct","cache")
    if x.Reduction!=nil||favorable(x){t.Fatal("missing data credited")}
}
func TestPowerParser(t *testing.T){
    raw:="*** Sampled system activity (Sat Dec 19 12:00:01 2026 +0000) (1000.0ms elapsed) ***\nCPU Power: 2000 mW\n"
    s,err:=parsePower(strings.NewReader(raw),time.UTC)
    if err!=nil||len(s)!=1||s[0].Milliwatts!=2000{t.Fatalf("bad sample %v %v",s,err)}
}
