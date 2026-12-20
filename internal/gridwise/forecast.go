package gridwise

import (
	"fmt"
	"math"
	"sort"
	"time"
)

type ForecastResult struct {
	Dataset string `json:"dataset"`
	Region string `json:"region"`
	Metric string `json:"metric"`
	Provenance string `json:"provenance"`
	Unit string `json:"unit"`
	Model string `json:"selected_model"`
	HoldoutMonths int `json:"holdout_months"`
	NaiveMAE float64 `json:"naive_mae"`
	SeasonalMAE float64 `json:"seasonal_naive_mae"`
	RegressionMAE float64 `json:"regression_mae"`
	NextPeriod string `json:"next_period"`
	NextValue float64 `json:"next_prediction"`
}

func features(i int) [4]float64 {
	a:=2*math.Pi*float64(i)/12
	return [4]float64{1,float64(i)/12,math.Sin(a),math.Cos(a)}
}

// Four-feature ridge regression, fitted by Gaussian elimination over normal equations.
func fit(y []float64)([4]float64,error){
	var a [4][5]float64
	for i,v:=range y{
		x:=features(i)
		for j:=0;j<4;j++{for k:=0;k<4;k++{a[j][k]+=x[j]*x[k]};a[j][4]+=x[j]*v}
	}
	for i:=1;i<4;i++{a[i][i]+=1e-6}
	for k:=0;k<4;k++{
		p:=k;for i:=k+1;i<4;i++{if math.Abs(a[i][k])>math.Abs(a[p][k]){p=i}}
		a[k],a[p]=a[p],a[k];d:=a[k][k]
		if math.Abs(d)<1e-12{return [4]float64{},fmt.Errorf("singular regression")}
		for j:=k;j<5;j++{a[k][j]/=d}
		for i:=0;i<4;i++{if i!=k{m:=a[i][k];for j:=k;j<5;j++{a[i][j]-=m*a[k][j]}}}
	}
	return [4]float64{a[0][4],a[1][4],a[2][4],a[3][4]},nil
}

func predict(w [4]float64,i int)float64{
	x:=features(i);var v float64
	for j:=range w{v+=w[j]*x[j]}
	return math.Max(v,0)
}

func Forecast(rows []Observation,dataset,region,metric string)(ForecastResult,error){
	if metric!="electricity_consumption" && metric!="water_consumption" && metric!="water_billed_raw"{return ForecastResult{},fmt.Errorf("forecast supports electricity consumption, water consumption and unverified billed-water series only")}
	var series []Observation
	for _,r:=range rows{if r.Dataset==dataset && r.Region==region && r.Metric==metric{series=append(series,r)}}
	if len(series)<24{return ForecastResult{},fmt.Errorf("need at least 24 consecutive months; have %d",len(series))}
	if err:=ValidateAll(series);err!=nil{return ForecastResult{},err}
	sort.Slice(series,func(i,j int)bool{return series[i].Period.Before(series[j].Period)})
	y:=make([]float64,len(series))
	start:=series[0].Period
	for i,r:=range series{
		if r.Period.Format("2006-01")!=start.AddDate(0,i,0).Format("2006-01"){return ForecastResult{},fmt.Errorf("missing month before %s",r.Period.Format("2006-01"))}
		if r.Provenance!=series[0].Provenance || r.Unit!=series[0].Unit{return ForecastResult{},fmt.Errorf("mixed provenance or units")}
		y[i]=r.Value
	}
	const holdout=6
	// Walk-forward one-step validation: never fit on the forecast month or future.
	var naive,seasonal,regression float64
	for i:=len(y)-holdout;i<len(y);i++{
		w,err:=fit(y[:i]);if err!=nil{return ForecastResult{},err}
		naive+=math.Abs(y[i]-y[i-1])
		seasonal+=math.Abs(y[i]-y[i-12])
		regression+=math.Abs(y[i]-predict(w,i))
	}
	naive/=holdout;seasonal/=holdout;regression/=holdout
	model:="last_month";next:=y[len(y)-1];best:=naive
	if seasonal<best{model="seasonal_naive";best=seasonal;next=y[len(y)-12]}
	if regression<best{w,err:=fit(y);if err!=nil{return ForecastResult{},err};model="seasonal_ridge_regression";next=predict(w,len(y))}
	return ForecastResult{dataset,region,metric,series[0].Provenance,series[0].Unit,model,holdout,naive,seasonal,regression,start.AddDate(0,len(y),0).Format(time.DateOnly),next},nil
}
