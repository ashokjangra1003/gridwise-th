package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"gridwise-th/internal/capacity"
)

func testApp(t *testing.T) http.Handler {
	t.Helper()
	s:=capacity.Scenario{ID:"test",Provenance:"synthetic",Budget:capacity.Budget{PeakMW:10,WaterM3Day:100},Projects:[]capacity.Project{{ID:"A",ITPeakMW:1,PUE:1.25,Utilization:.5,WUELPerKWh:1,Benefit:3}}}
	h,e:=handler(app{dataDir:t.TempDir(),scenario:s},map[string]bool{"localhost:8080":true})
	if e!=nil{t.Fatal(e)}
	return h
}

func TestMissingFilesAndAssets(t *testing.T){
	h:=testApp(t)
	for _,path:=range []string{"/","/api/dashboard","/api/scenario"}{
		req:=httptest.NewRequest("GET","http://localhost:8080"+path,nil)
		w:=httptest.NewRecorder();h.ServeHTTP(w,req)
		if w.Code!=200{t.Fatalf("%s => %d",path,w.Code)}
		if path=="/api/dashboard" && !strings.Contains(w.Body.String(),"Dataset not available"){t.Fatal("missing file not reported")}
	}
}

func TestRejectNonlocal(t *testing.T){
	h:=testApp(t)
	req:=httptest.NewRequest("GET","http://example.invalid/api/dashboard",nil)
	w:=httptest.NewRecorder();h.ServeHTTP(w,req)
	if w.Code!=403{t.Fatal(w.Code)}
}

func TestRejectNonSynthetic(t *testing.T){
	h:=testApp(t)
	req:=httptest.NewRequest("POST","http://localhost:8080/api/scenario",strings.NewReader(`{"scenario_id":"wrong","provenance":"reported","budget":{"incremental_peak_power_mw":10,"incremental_water_m3_per_day":10},"projects":[]}`))
	req.Header.Set("Content-Type","application/json")
	w:=httptest.NewRecorder();h.ServeHTTP(w,req)
	if w.Code!=400{t.Fatal(w.Code,w.Body.String())}
}
