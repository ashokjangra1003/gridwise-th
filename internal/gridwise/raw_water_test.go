package gridwise

import (
	"bytes"
	"math"
	"testing"
)

func TestUnverifiedWaterMetric(t *testing.T){
	rows:=Demo()
	for i:=range rows {
		if rows[i].Metric=="water_consumption"{
			rows[i].Metric="water_billed_raw"
			rows[i].Unit="source_unit_unverified"
			rows[i].Dataset="raw_demo"
		}
	}
	var b bytes.Buffer
	if err:=WriteCSV(&b,rows);err!=nil{t.Fatal(err)}
	read,err:=ReadCSV(&b)
	if err!=nil{t.Fatal(err)}
	f,err:=Forecast(read,"raw_demo","DEMO_METRO","water_billed_raw")
	if err!=nil{t.Fatal(err)}
	if f.Unit!="source_unit_unverified"||f.NextPeriod!="2026-01-01"||math.IsNaN(f.NextValue){t.Fatalf("unexpected raw forecast %+v",f)}
	if _,_,err:=Normalize("water_billed_raw","m3",1000);err==nil{t.Fatal("raw metric accepted a physical unit")}
	if _,_,err:=Normalize("water_consumption","source_unit_unverified",1000);err==nil{t.Fatal("physical metric accepted an unverified unit")}
}
