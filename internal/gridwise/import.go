package gridwise

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

type ImportConfig struct {
	Region, Metric, Dataset, SourceURL string
	PeriodCol, YearCol, MonthCol, ValueCol, UnitCol, Unit string
	FilterCol, FilterValue string
}

func number(s string)(float64,error){return strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(s),",",""),64)}
func parseMonthNumber(s string)(int,error){
	s=strings.TrimSpace(s)
	if n,err:=strconv.Atoi(s);err==nil{return n,nil}
	for i:=1;i<=12;i++{
		m:=time.Month(i).String()
		if strings.EqualFold(s,m)||strings.EqualFold(s,m[:3]){return i,nil}
	}
	return 0,fmt.Errorf("unrecognized month %q; use 1–12 or English month names",s)
}

func ImportCSV(r io.Reader,c ImportConfig)([]Observation,error){
	if (c.PeriodCol=="") == (c.YearCol=="" || c.MonthCol=="") {return nil,fmt.Errorf("specify either -period-col or both -year-col and -month-col")}
	if (c.UnitCol=="") == (c.Unit==""){return nil,fmt.Errorf("specify exactly one of -unit-col and -unit")}
	cr:=csv.NewReader(r)
	head,err:=cr.Read();if err!=nil{return nil,err}
	index:=map[string]int{}
	for i,h:=range head{
		h=strings.TrimSpace(strings.TrimPrefix(h,"\uFEFF"))
		if _,ok:=index[h];ok{return nil,fmt.Errorf("duplicate header %q",h)}
		index[h]=i
	}
	for _,name:=range []string{c.PeriodCol,c.YearCol,c.MonthCol,c.ValueCol,c.UnitCol,c.FilterCol}{
		if name!=""{if _,ok:=index[name];!ok{return nil,fmt.Errorf("column %q missing; headers: %v",name,head)}}
	}
	if c.ValueCol==""{return nil,fmt.Errorf("value column required")}
	var rows []Observation
	for line:=2;;line++{
		rec,e:=cr.Read();if e==io.EOF{break};if e!=nil{return nil,fmt.Errorf("line %d: %w",line,e)}
		get:=func(name string)string{return strings.TrimSpace(rec[index[name]])}
		if c.FilterCol!="" && !strings.EqualFold(get(c.FilterCol),strings.TrimSpace(c.FilterValue)){continue}
		var t time.Time
		if c.PeriodCol!=""{t,e=ParseMonth(get(c.PeriodCol))}else{
			y,ye:=strconv.Atoi(get(c.YearCol));m,me:=parseMonthNumber(get(c.MonthCol))
			if ye!=nil{return nil,fmt.Errorf("line %d invalid year",line)};if me!=nil{return nil,me}
			t,e=Month(y,m)
		}
		if e!=nil{return nil,fmt.Errorf("line %d: %w",line,e)}
		v,e:=number(get(c.ValueCol));if e!=nil{return nil,fmt.Errorf("line %d invalid numeric value: %w",line,e)}
		u:=c.Unit;if c.UnitCol!=""{u=get(c.UnitCol)}
		v,u,e=Normalize(c.Metric,u,v);if e!=nil{return nil,fmt.Errorf("line %d: %w",line,e)}
		rows=append(rows,Observation{t,c.Region,c.Metric,v,u,"reported",c.Dataset,c.SourceURL})
	}
	return rows,ValidateAll(rows)
}
