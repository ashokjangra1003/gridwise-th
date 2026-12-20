package main

import (
	"math"
	"testing"
)

func TestUnits(t *testing.T){
	s:=Scenario{ID:"test",Provenance:"synthetic",Budget:Budget{50,1000},Projects:[]Project{{"A",10,1.25,0.5,1.2,5}}}
	p,err:=Assess(s);if err!=nil{t.Fatal(err)}
	if p[0].PeakMW!=12.5||p[0].ITMWhDay!=120||math.Abs(p[0].WaterM3Day-144)>1e-9{t.Fatalf("bad units: %+v",p[0])}
}

func TestExactBetterThanGreedy(t *testing.T){
	// A has higher benefit per MW but selecting it blocks B+C.
	s:=Scenario{ID:"test",Provenance:"synthetic",Budget:Budget{10,100},Projects:[]Project{
		{"A",6,1,1,0,12},{"B",5,1,1,0,9},{"C",5,1,1,0,9},
	}}
	r,err:=Plan(s);if err!=nil{t.Fatal(err)}
	if r.Results[0].Benefit!=12||r.Results[1].Benefit!=12||r.Results[2].Benefit!=18{t.Fatalf("unexpected %+v",r.Results)}
	for _,a:=range r.Results{if !a.Feasible{t.Fatalf("over budget: %+v",a)}}
}

func TestWaterConstraint(t *testing.T){
	s:=Scenario{ID:"test",Provenance:"synthetic",Budget:Budget{100,25},Projects:[]Project{
		{"A",5,1.2,1,1,100},{"B",1,1.2,1,1,10},
	}}
	r,err:=Plan(s);if err!=nil{t.Fatal(err)}
	for _,a:=range r.Results{if !a.Feasible||len(a.Selected)!=1||a.Selected[0]!="B"{t.Fatalf("water constraint missed: %+v",a)}}
}

func TestRejectInvalid(t *testing.T){
	s:=Scenario{ID:"test",Provenance:"reported",Budget:Budget{50,1000},Projects:[]Project{{"A",10,1.25,.5,1.2,5}}}
	if _,err:=Plan(s);err==nil{t.Fatal("non-synthetic scenario accepted")}
	s.Provenance="synthetic"
	s.Projects[0].PUE=0.8
	if _,err:=Plan(s);err==nil{t.Fatal("invalid PUE accepted")}
	s.Projects[0].PUE=1.25
	s.Projects[0].Utilization=math.NaN()
	if _,err:=Plan(s);err==nil{t.Fatal("non-finite utilization accepted")}
}

func TestNoProjectFits(t *testing.T){
	s:=Scenario{ID:"test",Provenance:"synthetic",Budget:Budget{1,1},Projects:[]Project{{"A",10,1.25,.5,1.2,5}}}
	r,err:=Plan(s);if err!=nil{t.Fatal(err)}
	for _,a:=range r.Results{if len(a.Selected)!=0||!a.Feasible{t.Fatalf("unexpected %+v",a)}}
}
