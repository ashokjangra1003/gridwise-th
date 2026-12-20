package gridwise

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const WeatherSource = "https://open-meteo.com/en/docs/historical-weather-api"

type WeatherResponse struct {
	Daily struct {
		Time []string `json:"time"`
		Temperature []*float64 `json:"temperature_2m_mean"`
		Rainfall []*float64 `json:"precipitation_sum"`
	} `json:"daily"`
}

func FetchWeather(ctx context.Context, lat,lon float64, region string, start,end time.Time)([]Observation,error){
	if start.Day()!=1 {
		return nil,fmt.Errorf("invalid dates")
	}
	if end.AddDate(0,0,1).Day()!=1 || end.Before(start){return nil,fmt.Errorf("request full calendar months: start on day one and end on last day")}
	if math.IsNaN(lat)||math.IsNaN(lon)||lat < -90||lat>90||lon < -180||lon>180{return nil,fmt.Errorf("invalid coordinates")}
	if end.After(start.AddDate(2,0,-1)){return nil,fmt.Errorf("request at most 24 months at a time")}
	q:=url.Values{
		"latitude":{strconv.FormatFloat(lat,'f',6,64)},
		"longitude":{strconv.FormatFloat(lon,'f',6,64)},
		"start_date":{start.Format(time.DateOnly)},"end_date":{end.Format(time.DateOnly)},
		"daily":{"temperature_2m_mean,precipitation_sum"},"timezone":{"Asia/Bangkok"},
	}
	req,err:=http.NewRequestWithContext(ctx,http.MethodGet,"https://archive-api.open-meteo.com/v1/archive?"+q.Encode(),nil);if err!=nil{return nil,err}
	client:=&http.Client{Timeout:45*time.Second}
	resp,err:=client.Do(req);if err!=nil{return nil,err};defer resp.Body.Close()
	if resp.StatusCode!=http.StatusOK{return nil,fmt.Errorf("Open-Meteo HTTP %d",resp.StatusCode)}
	var data WeatherResponse
	if err=json.NewDecoder(resp.Body).Decode(&data);err!=nil{return nil,err}
	dataset:=fmt.Sprintf("open_meteo_archive_%.6f_%.6f",lat,lon)
	return AggregateWeather(data,region,dataset,start,end)
}

func AggregateWeather(data WeatherResponse,region,dataset string,start,end time.Time)([]Observation,error){
	d:=data.Daily;n:=len(d.Time)
	expected:=0
	for t:=start;!t.After(end);t=t.AddDate(0,0,1){expected++}
	if n==0 || n!=expected || len(d.Temperature)!=n || len(d.Rainfall)!=n{return nil,fmt.Errorf("incomplete daily weather response")}
	var result []Observation
	var sumTemp,sumRain float64
	count:=0;monthStart:=start
	for i,s:=range d.Time{
		t:=start.AddDate(0,0,i)
		if s!=t.Format(time.DateOnly)||d.Temperature[i]==nil||d.Rainfall[i]==nil{return nil,fmt.Errorf("missing weather on expected day %s",t.Format(time.DateOnly))}
		if _,_,err:=Normalize("temperature_mean","C",*d.Temperature[i]);err!=nil{return nil,err}
		if _,_,err:=Normalize("rainfall_total","mm",*d.Rainfall[i]);err!=nil{return nil,err}
		sumTemp+=*d.Temperature[i];sumRain+=*d.Rainfall[i];count++
		if t.AddDate(0,0,1).Day()==1{
			result=append(result,
				Observation{monthStart,region,"temperature_mean",sumTemp/float64(count),"C","modelled",dataset,WeatherSource},
				Observation{monthStart,region,"rainfall_total",sumRain,"mm","modelled",dataset,WeatherSource})
			sumTemp=0;sumRain=0;count=0;monthStart=t.AddDate(0,0,1)
		}
	}
	if count!=0{return nil,fmt.Errorf("incomplete final weather month")}
	return result,ValidateAll(result)
}
