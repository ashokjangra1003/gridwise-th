package main

import (
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gridwise-th/internal/capacity"
	"gridwise-th/internal/gridwise"
)

//go:embed web
var web embed.FS

type point struct {
	Period string `json:"period"`
	Value float64 `json:"value"`
}

type series struct {
	Title string `json:"title"`
	Region string `json:"region"`
	Unit string `json:"unit"`
	Provenance string `json:"provenance"`
	Points []point `json:"points"`
	Forecast *gridwise.ForecastResult `json:"forecast,omitempty"`
	Error string `json:"error,omitempty"`
	ForecastError string `json:"forecast_error,omitempty"`
}

type app struct {
	dataDir string
	scenario capacity.Scenario
}

func loadSeries(path,title,dataset,region,metric,unit string) series {
	s:=series{Title:title,Region:region,Unit:unit,Provenance:"reported",Points:[]point{}}
	f,err:=os.Open(path)
	if err!=nil {
		s.Error="Dataset not available. Generate the normalized CSV first."
		return s
	}
	defer f.Close()
	rows,err:=gridwise.ReadCSV(f)
	if err!=nil {
		s.Error="The dataset failed validation. Run gridwise validate on the CSV."
		return s
	}
	for _,r:=range rows{
		if r.Dataset==dataset && r.Region==region && r.Metric==metric{
			if r.Unit!=unit || r.Provenance!="reported" {
				s.Error="Source series has unexpected units or provenance."
				s.Points=[]point{}
				return s
			}
			s.Points=append(s.Points,point{r.Period.Format("2006-01"),r.Value})
		}
	}
	if len(s.Points)==0 {s.Error="No matching observations in the source file.";return s}
	sort.Slice(s.Points,func(i,j int)bool{return s.Points[i].Period<s.Points[j].Period})
	fc,err:=gridwise.Forecast(rows,dataset,region,metric)
	if err!=nil{s.ForecastError=err.Error();return s}
	s.Forecast=&fc
	return s
}

func jsonResponse(w http.ResponseWriter,status int,v any){
	w.Header().Set("Content-Type","application/json")
	w.Header().Set("Cache-Control","no-store")
	w.WriteHeader(status)
	if err:=json.NewEncoder(w).Encode(v);err!=nil{log.Print("response encoding:",err)}
}

func (a app) dashboard(w http.ResponseWriter,r *http.Request){
	if r.Method!=http.MethodGet {w.Header().Set("Allow","GET");http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
	e:=loadSeries(filepath.Join(a.dataDir,"mea-electricity-monthly-2002-2026.csv"),"Electricity consumption","eppo_mea_grand_total_monthly","MEA service area","electricity_consumption","MWh")
	water:=loadSeries(filepath.Join(a.dataDir,"mwa-water-raw-monthly.csv"),"Billed water quantity","mwa_three_provinces_complete_geo_raw_monthly","Bangkok, Nonthaburi, Samut Prakan","water_billed_raw","source_unit_unverified")
	jsonResponse(w,http.StatusOK,struct{Electricity series `json:"electricity"`; Water series `json:"water"`}{e,water})
}

func (a app) scenarioHandler(w http.ResponseWriter,r *http.Request){
	switch r.Method{
	case http.MethodGet:
		jsonResponse(w,http.StatusOK,a.scenario)
	case http.MethodPost:
		mt,_,err:=mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err!=nil || mt!="application/json" {
			jsonResponse(w,http.StatusUnsupportedMediaType,map[string]string{"error":"Content-Type must be application/json"})
			return
		}
		dec:=json.NewDecoder(http.MaxBytesReader(w,r.Body,64<<10));dec.DisallowUnknownFields()
		var s capacity.Scenario
		if err=dec.Decode(&s);err!=nil{jsonResponse(w,http.StatusBadRequest,map[string]string{"error":"Invalid scenario JSON."});return}
		var extra any
		if err=dec.Decode(&extra);err!=io.EOF{jsonResponse(w,http.StatusBadRequest,map[string]string{"error":"Expected a single scenario JSON document."});return}
		result,err:=capacity.Plan(s)
		if err!=nil{jsonResponse(w,http.StatusBadRequest,map[string]string{"error":err.Error()});return}
		jsonResponse(w,http.StatusOK,result)
	default:
		w.Header().Set("Allow","GET, POST")
		http.Error(w,"method not allowed",http.StatusMethodNotAllowed)
	}
}

func readScenario(path string)(capacity.Scenario,error){
	f,err:=os.Open(path);if err!=nil{return capacity.Scenario{},err};defer f.Close()
	d:=json.NewDecoder(f);d.DisallowUnknownFields()
	var s capacity.Scenario
	if err=d.Decode(&s);err!=nil{return s,err}
	var extra any
	if err=d.Decode(&extra);err!=io.EOF{return s,errors.New("scenario must contain exactly one JSON document")}
	_,err=capacity.Plan(s)
	return s,err
}

func handler(a app, allowedHosts map[string]bool) (http.Handler,error) {
	assets,err:=fs.Sub(web,"web");if err!=nil{return nil,err}
	mux:=http.NewServeMux()
	mux.HandleFunc("/api/dashboard",a.dashboard)
	mux.HandleFunc("/api/scenario",a.scenarioHandler)
	mux.Handle("/",http.FileServer(http.FS(assets)))
	return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		// Local research tool, not intended to be exposed on a network.
		if !allowedHosts[r.Host]{
			http.Error(w,"local host required",http.StatusForbidden)
			return
		}
		if origin:=r.Header.Get("Origin");origin!=""&&r.Method==http.MethodPost&&origin!="http://"+r.Host{
			http.Error(w,"cross-origin requests not accepted",http.StatusForbidden);return
		}
		w.Header().Set("X-Content-Type-Options","nosniff")
		w.Header().Set("X-Frame-Options","DENY")
		w.Header().Set("Referrer-Policy","no-referrer")
		w.Header().Set("Content-Security-Policy","default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		mux.ServeHTTP(w,r)
	}),nil
}

func run(args []string)error{
	flags:=flag.NewFlagSet("gridwise-web",flag.ContinueOnError)
	port:=flags.Int("port",8080,"local TCP port")
	dir:=flags.String("data-dir","data/normalized","directory containing normalized CSV files")
	scenarioPath:=flags.String("scenario","examples/scenario-demo.json","default synthetic scenario")
	if err:=flags.Parse(args);err!=nil{return err}
	if *port<1||*port>65535{return errors.New("invalid local port")}
	s,err:=readScenario(*scenarioPath)
	if err!=nil{return fmt.Errorf("default scenario: %w",err)}
	local:=fmt.Sprintf("127.0.0.1:%d",*port)
	hosts:=map[string]bool{local:true,fmt.Sprintf("localhost:%d",*port):true}
	if *port==80{hosts["127.0.0.1"]=true;hosts["localhost"]=true}
	h,err:=handler(app{*dir,s},hosts);if err!=nil{return err}
	server:=&http.Server{
		Addr:local,Handler:h,
		ReadHeaderTimeout:5*time.Second,ReadTimeout:15*time.Second,
		WriteTimeout:30*time.Second,IdleTimeout:30*time.Second,
		MaxHeaderBytes:16<<10,
	}
	log.Printf("GridWise TH dashboard: http://%s",local)
	return server.ListenAndServe()
}

func main(){
	err:=run(os.Args[1:])
	if err!=nil&&!errors.Is(err,flag.ErrHelp)&&!errors.Is(err,http.ErrServerClosed){
		fmt.Fprintln(os.Stderr,"gridwise-web:",strings.TrimSpace(err.Error()))
		os.Exit(1)
	}
}
