package main

import (
    "math"
    "testing"
)

func TestV3TraceDesign(t *testing.T){
    for block:=1;block<=evalBlocks;block++{
        s,err:=v3MixedTrace(block);if err!=nil{t.Fatal(err)}
        n:=0
        for _,w:=range s.Waves{
            n+=w.Jobs
            if w.Arrival+w.Deadline>s.Horizon||!validWork(w.Jobs,w.Rounds){t.Fatal("invalid wave")}
        }
        if n!=720||s.Horizon>=runTimeout {t.Fatal("invalid trace size")}
    }
}
func TestV3LearnStrongestStatic(t *testing.T){
    var profiles []profileModel
    for _,class:=range v3Classes{
        models:=[]planModel{
            {Plan:fixedPlan,MeanWh:.03,Ready:true},
            {Plan:batchedPlan,MeanWh:.02,Ready:true},
            {Plan:plan{2,8},MeanWh:.01,Ready:class!="interactive"},
            {Plan:plan{1,8},MeanWh:.001,Ready:false},
        }
        profiles=append(profiles,learnProfile(class,models))
    }
    p,_:=bestStatic(profiles)
    if p!=batchedPlan{t.Fatal("ineligible static plan selected")}
}
func TestV3BootstrapKnownRatio(t *testing.T){
    pairs:=[]v3Pair{{1,.8},{2,1.6},{3,2.4}}
    v,err:=pairedReduction(pairs);if err!=nil||math.Abs(v-20)>1e-9{t.Fatalf("reduction %v %v",v,err)}
    low,high,err:=pairedBootstrap(pairs,1)
    if err!=nil||math.Abs(low-20)>1e-9||math.Abs(high-20)>1e-9{t.Fatalf("CI %v %v %v",low,high,err)}
    if _,err:=pairedReduction([]v3Pair{{0,1}});err==nil{t.Fatal("zero denominator accepted")}
}
func TestV3NoSavingsClaimForIdenticalOrMissingPolicy(t *testing.T){
    table:=map[int]map[string]v3Observation{}
    a,b:=1.0,.8
    for i:=1;i<=evalBlocks;i++{
        table[i]=map[string]v3Observation{
            "fixed":{Energy:powerEstimate{Valid:true,EstimatedCPUWh:&a},Plans:[]plan{fixedPlan}},
            "adaptive":{Energy:powerEstimate{Valid:true,EstimatedCPUWh:&b},Plans:[]plan{fixedPlan}},
        }
    }
    c:=v3Compare(table,"fixed","adaptive")
    if c.DifferentPolicyBlocks!=0||c.ObservedReduction==nil||c.Evidence!="Identical wave plans: observed differences are repeatability/noise, not a policy benefit."{t.Fatal("identical policies credited")}
    delete(table,1)
    c=v3Compare(table,"fixed","adaptive")
    if c.ObservedReduction!=nil||c.MatchedBlocks!=9{t.Fatal("missing block credited")}
}
