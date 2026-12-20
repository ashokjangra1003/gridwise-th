package gridwise

import (
	"bytes"
	"math"
	"strings"
	"testing"
	"time"
)

func TestImport(t *testing.T){
	raw:="Year,Month,Sector,Quantity,UNIT\n2567,January,RESIDENTIAL,12.5,GWh\n2567,January,COMMERCIAL,7,GWh\n2567,February,RESIDENTIAL,13000,MWh\n"
	c:=ImportConfig{Region:"Test",Metric:"electricity_consumption",Dataset:"fixture",SourceURL:"fixture:test",YearCol:"Year",MonthCol:"Month",ValueCol:"Quantity",UnitCol:"UNIT",FilterCol:"Sector",FilterValue:"RESIDENTIAL"}
	rows,err:=ImportCSV(strings.NewReader(raw),c);if err!=nil{t.Fatal(err)}
	if len(rows)!=2||rows[0].Value!=12500||rows[0].Period.Format("2006-01")!="2024-01"{t.Fatalf("unexpected rows %+v",rows)}
	var b bytes.Buffer
	if err:=WriteCSV(&b,rows);err!=nil{t.Fatal(err)}
	back,err:=ReadCSV(&b);if err!=nil||len(back)!=2{t.Fatalf("round trip: %v %v",back,err)}
	c.FilterCol=""
	if _,err=ImportCSV(strings.NewReader(raw),c);err==nil{t.Fatal("duplicate not rejected")}
}

func TestForecastDemo(t *testing.T){
	rows:=Demo()
	r,err:=Forecast(rows,"demo_v1","DEMO_METRO","electricity_consumption")
	if err!=nil{t.Fatal(err)}
	if r.Model!="seasonal_ridge_regression"||r.RegressionMAE>=r.NaiveMAE||r.NextPeriod!="2026-01-01"||math.Abs(r.NextValue-112000)>1{t.Fatalf("unexpected forecast %+v",r)}
}

func TestForecastMissingMonth(t *testing.T){
	rows:=Demo()
	rows=append(rows[:2],rows[4:]...)
	if _,err:=Forecast(rows,"demo_v1","DEMO_METRO","water_consumption");err==nil{t.Fatal("missing month accepted")}
}

func TestRejectInvalid(t *testing.T){
	for _,v:=range []float64{math.NaN(),math.Inf(1),-1}{if _,_,err:=Normalize("water_consumption","m3",v);err==nil{t.Fatalf("accepted %v",v)}}
	if _,err:=ParseMonth("2024-02-02");err==nil{t.Fatal("accepted partial month")}
}

func TestWeatherAggregation(t *testing.T){
	from,_:=time.Parse(time.DateOnly,"2024-02-01");to,_:=time.Parse(time.DateOnly,"2024-02-29")
	temp,rain:=30.0,2.0
	var w WeatherResponse
	for d:=from;!d.After(to);d=d.AddDate(0,0,1){w.Daily.Time=append(w.Daily.Time,d.Format(time.DateOnly));w.Daily.Temperature=append(w.Daily.Temperature,&temp);w.Daily.Rainfall=append(w.Daily.Rainfall,&rain)}
	rows,err:=AggregateWeather(w,"Bangkok","weather_fixture",from,to)
	if err!=nil||len(rows)!=2||rows[0].Value!=30||rows[1].Value!=58{t.Fatalf("unexpected %v %v",rows,err)}
	w.Daily.Rainfall[0]=nil
	if _,err=AggregateWeather(w,"Bangkok","weather_fixture",from,to);err==nil{t.Fatal("missing data accepted")}
}
