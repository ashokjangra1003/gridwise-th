package main

// Compatibility aliases let the original CLI and its tests reuse the shared
// planner. There is one implementation, in internal/capacity.
import "gridwise-th/internal/capacity"

type Scenario = capacity.Scenario
type Budget = capacity.Budget
type Project = capacity.Project
type Assessed = capacity.Assessed
type Result = capacity.Result
type Report = capacity.Report

func Assess(s Scenario) ([]Assessed,error) { return capacity.Assess(s) }
func Plan(s Scenario) (Report,error) { return capacity.Plan(s) }
