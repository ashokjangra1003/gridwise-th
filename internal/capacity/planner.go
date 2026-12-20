package capacity

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// A scenario is intentionally restricted to synthetic planning inputs.
// Benefit points are caller-defined scenario weights, not predicted financial returns.
type Scenario struct {
	ID string `json:"scenario_id"`
	Provenance string `json:"provenance"`
	Budget Budget `json:"budget"`
	Projects []Project `json:"projects"`
}

type Budget struct {
	PeakMW float64 `json:"incremental_peak_power_mw"`
	WaterM3Day float64 `json:"incremental_water_m3_per_day"`
}

type Project struct {
	ID string `json:"id"`
	ITPeakMW float64 `json:"peak_it_power_mw"`
	PUE float64 `json:"assumed_pue"`
	Utilization float64 `json:"assumed_daily_it_utilization"`
	WUELPerKWh float64 `json:"assumed_site_water_l_per_it_kwh"`
	Benefit float64 `json:"synthetic_priority_points"`
}

type Assessed struct {
	ID string `json:"id"`
	PeakMW float64 `json:"estimated_peak_facility_power_mw"`
	WaterM3Day float64 `json:"estimated_site_water_m3_per_day"`
	ITMWhDay float64 `json:"estimated_it_energy_mwh_per_day"`
	Benefit float64 `json:"synthetic_priority_points"`
}

type Result struct {
	Algorithm string `json:"algorithm"`
	Selected []string `json:"selected_project_ids"`
	NotSelected []string `json:"not_selected_project_ids"`
	UsedPeakMW float64 `json:"used_peak_power_mw"`
	UsedWaterM3Day float64 `json:"used_water_m3_per_day"`
	RemainingPeakMW float64 `json:"remaining_hypothetical_power_mw"`
	RemainingWaterM3Day float64 `json:"remaining_hypothetical_water_m3_per_day"`
	Benefit float64 `json:"total_synthetic_priority_points"`
	Feasible bool `json:"within_hypothetical_budget"`
}

type Report struct {
	ID string `json:"scenario_id"`
	Provenance string `json:"provenance"`
	Limitations string `json:"limitations"`
	Budget Budget `json:"budget"`
	Projects []Assessed `json:"estimated_project_requirements"`
	Results []Result `json:"algorithm_comparison"`
}

func finite(x float64) bool {return !math.IsNaN(x) && !math.IsInf(x,0)}

func Assess(s Scenario)([]Assessed,error){
	if s.Provenance!="synthetic"{return nil,fmt.Errorf("only explicitly synthetic scenarios are supported")}
	if strings.TrimSpace(s.ID)==""{return nil,fmt.Errorf("scenario_id is required")}
	if !finite(s.Budget.PeakMW)||!finite(s.Budget.WaterM3Day)||s.Budget.PeakMW<=0||s.Budget.WaterM3Day<=0{return nil,fmt.Errorf("budgets must be finite and strictly positive")}
	if len(s.Projects)==0 || len(s.Projects)>18{return nil,fmt.Errorf("provide 1-18 hypothetical projects")}
	seen:=map[string]bool{}
	var assessed []Assessed
	totalBenefit:=0.0
	for _,p:=range s.Projects{
		id:=strings.TrimSpace(p.ID)
		if id==""||seen[id]{return nil,fmt.Errorf("project IDs must be unique and nonblank")}
		seen[id]=true
		if !finite(p.ITPeakMW)||p.ITPeakMW<=0||!finite(p.PUE)||p.PUE<1||
			!finite(p.Utilization)||p.Utilization<=0||p.Utilization>1||
			!finite(p.WUELPerKWh)||p.WUELPerKWh<0||!finite(p.Benefit)||p.Benefit<0{
			return nil,fmt.Errorf("invalid assumptions for project %s",id)
		}
		// Design peak facility load includes cooling and other overhead using PUE.
		peak:=p.ITPeakMW*p.PUE
		// Daily site-water consumption = IT MWh/day * L/IT kWh (kWh/MWh and L/m3 cancel).
		// This is a simplified constant-WUE model, not a live cooling forecast.
		energy:=p.ITPeakMW*24*p.Utilization
		water:=energy*p.WUELPerKWh
		totalBenefit+=p.Benefit
		if !finite(peak)||!finite(energy)||!finite(water)||!finite(totalBenefit){return nil,fmt.Errorf("numeric overflow in project %s",id)}
		assessed=append(assessed,Assessed{id,peak,water,energy,p.Benefit})
	}
	return assessed,nil
}

type allocation struct {
	ids []string
	peak, water, points float64
}

func (a allocation) add(p Assessed) allocation{
	next:=allocation{ids:append(append([]string{},a.ids...),p.ID),peak:a.peak+p.PeakMW,water:a.water+p.WaterM3Day,points:a.points+p.Benefit}
	return next
}

func feasible(a allocation,b Budget)bool{
	// No epsilon is added to resource budgets: the planner never enlarges them.
	return a.peak<=b.PeakMW && a.water<=b.WaterM3Day
}

func firstFit(projects []Assessed,b Budget)allocation{
	var a allocation
	for _,p:=range projects{
		if p.Benefit==0{continue}
		n:=a.add(p)
		if feasible(n,b){a=n}
	}
	return a
}

func greedy(projects []Assessed,b Budget)allocation{
	p:=append([]Assessed{},projects...)
	score:=func(x Assessed)float64{
		// Largest fraction of either budget is a simple synthetic scarcity proxy.
		load:=math.Max(x.PeakMW/b.PeakMW,x.WaterM3Day/b.WaterM3Day)
		return x.Benefit/load
	}
	sort.SliceStable(p,func(i,j int)bool{
		x,y:=score(p[i]),score(p[j])
		if x==y{return p[i].ID<p[j].ID}
		return x>y
	})
	return firstFit(p,b)
}

func exact(projects []Assessed,b Budget)allocation{
	// Enumerate feasible include/exclude combinations. At 18 projects, at most
	// 262144 combinations. No request, live workload, or real facility is changed.
	var best allocation
	cost:=func(a allocation)float64{return a.peak/b.PeakMW+a.water/b.WaterM3Day}
	var visit func(int,allocation)
	visit=func(i int,a allocation){
		if i==len(projects){
			if a.points>best.points || (a.points==best.points && cost(a)<cost(best)){best=a}
			return
		}
		visit(i+1,a)
		if projects[i].Benefit>0{
			n:=a.add(projects[i])
			if feasible(n,b){visit(i+1,n)}
		}
	}
	visit(0,allocation{})
	return best
}

func result(name string,a allocation,projects []Assessed,b Budget)Result{
	ids:=map[string]bool{}
	sel:=append([]string{},a.ids...)
	sort.Strings(sel)
	for _,id:=range sel{ids[id]=true}
	skipped:=[]string{}
	for _,p:=range projects{if !ids[p.ID]{skipped=append(skipped,p.ID)}}
	sort.Strings(skipped)
	return Result{name,sel,skipped,a.peak,a.water,b.PeakMW-a.peak,b.WaterM3Day-a.water,a.points,feasible(a,b)}
}

func Plan(s Scenario)(Report,error){
	p,err:=Assess(s);if err!=nil{return Report{},err}
	picks:=[]Result{
		result("first_fit",firstFit(p,s.Budget),p,s.Budget),
		result("greedy_resource_ratio",greedy(p,s.Budget),p,s.Budget),
		result("exact_subset_search",exact(p,s.Budget),p,s.Budget),
	}
	return Report{
		ID:s.ID,Provenance:"synthetic",
		Limitations:"Illustrative assumptions only. Resource budgets are hypothetical incremental allowances, not measured or available utilities. Priority points are synthetic. No regulatory approval, operational instructions or physical water inference.",
		Budget:s.Budget,Projects:p,Results:picks,
	},nil
}
