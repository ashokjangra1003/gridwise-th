package gridwise

import (
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
)

var Header = []string{"period", "region", "metric", "value", "unit", "provenance", "dataset", "source_url"}

type Observation struct {
	Period time.Time
	Region, Metric string
	Value float64
	Unit, Provenance, Dataset, SourceURL string
}

func Month(year, month int) (time.Time, error) {
	if year >= 2400 && year <= 2700 { year -= 543 } // Thai Buddhist Era.
	if year < 1900 || year > 2200 || month < 1 || month > 12 {
		return time.Time{}, fmt.Errorf("invalid year/month %d/%d", year, month)
	}
	return time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC), nil
}

func ParseMonth(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"2006-01", "2006-01-02"} {
		t, err := time.Parse(layout, s)
		if err == nil && t.Day() == 1 { return Month(t.Year(), int(t.Month())) }
	}
	return time.Time{}, fmt.Errorf("expected YYYY-MM or first day YYYY-MM-01: %q", s)
}

func Normalize(metric, unit string, value float64) (float64, string, error) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, "", fmt.Errorf("non-finite value")
	}
	u := strings.ToLower(strings.TrimSpace(unit))
	canonical := ""
	switch metric {
	case "electricity_consumption":
		canonical = "MWh"
		switch u { case "kwh": value /= 1000; case "mwh": case "gwh": value *= 1000; default: return 0,"",fmt.Errorf("unsupported electricity unit %q", unit) }
	case "water_consumption":
		canonical = "m3"
		switch u { case "m3", "m³": case "litre", "liter", "l": value /= 1000; default: return 0,"",fmt.Errorf("unsupported water unit %q", unit) }
	case "water_billed_raw":
        canonical = "source_unit_unverified"
        if u != canonical { return 0,"",fmt.Errorf("raw billed-water series must keep unverified source units") }
    case "temperature_mean":
		canonical = "C"
		if u != "c" && u != "°c" { return 0,"",fmt.Errorf("unsupported temperature unit %q", unit) }
	case "rainfall_total":
		canonical = "mm"
		if u != "mm" { return 0,"",fmt.Errorf("unsupported rainfall unit %q", unit) }
	default:
		return 0,"",fmt.Errorf("unknown metric %q", metric)
	}
	if math.IsInf(value,0) || (metric != "temperature_mean" && value < 0) {
		return 0,"",fmt.Errorf("invalid value for %s",metric)
	}
	return value, canonical,nil
}

func Validate(o Observation) error {
	if o.Period.IsZero() || o.Period.Day() != 1 { return fmt.Errorf("period must be first day of month") }
	if strings.TrimSpace(o.Region)=="" || strings.TrimSpace(o.Dataset)=="" || strings.TrimSpace(o.SourceURL)=="" { return fmt.Errorf("region, dataset and source are required") }
	for _, s := range []string{o.Region,o.Dataset,o.SourceURL} {
		if strings.ContainsAny(s,"\r\n") { return fmt.Errorf("multiline fields are not supported") }
	}
	if o.Provenance!="reported" && o.Provenance!="modelled" && o.Provenance!="synthetic" { return fmt.Errorf("unknown provenance %q",o.Provenance) }
	_,unit,err:=Normalize(o.Metric,o.Unit,o.Value)
	if err!=nil{return err}; if unit!=o.Unit{return fmt.Errorf("expected canonical unit %s",unit)}
	return nil
}

func ValidateAll(rows []Observation) error {
	if len(rows)==0{return fmt.Errorf("no observations")}
	seen:=make(map[[4]string]bool)
	for i,o:=range rows{
		if err:=Validate(o);err!=nil{return fmt.Errorf("row %d: %w",i+1,err)}
		key:=[4]string{o.Dataset,o.Region,o.Metric,o.Period.Format("2006-01")}
		if seen[key]{return fmt.Errorf("duplicate monthly observation on row %d: %v; choose one sector or aggregate before import",i+1,key)}
		seen[key]=true
	}
	return nil
}

func ReadCSV(r io.Reader)([]Observation,error){
	cr:=csv.NewReader(r)
	h,err:=cr.Read();if err!=nil{return nil,err}
	if strings.Join(h,",")!=strings.Join(Header,","){return nil,fmt.Errorf("not canonical CSV; expected %s",strings.Join(Header,","))}
	var rows []Observation
	for {rec,err:=cr.Read();if err==io.EOF{break};if err!=nil{return nil,err}
		t,err:=ParseMonth(rec[0]);if err!=nil{return nil,err}
		v,err:=strconv.ParseFloat(rec[3],64);if err!=nil{return nil,err}
		rows=append(rows,Observation{t,rec[1],rec[2],v,rec[4],rec[5],rec[6],rec[7]})
	}
	return rows,ValidateAll(rows)
}

func WriteCSV(w io.Writer,rows []Observation)error{
	if err:=ValidateAll(rows);err!=nil{return err}
	cw:=csv.NewWriter(w)
	if err:=cw.Write(Header);err!=nil{return err}
	for _,o:=range rows {
		if err:=cw.Write([]string{o.Period.Format("2006-01-02"),o.Region,o.Metric,strconv.FormatFloat(o.Value,'f',-1,64),o.Unit,o.Provenance,o.Dataset,o.SourceURL});err!=nil{return err}
	}
	cw.Flush();return cw.Error()
}
