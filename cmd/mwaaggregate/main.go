// mwaaggregate converts MWA's public billed-consumption CSVs into a monthly,
// three-province, complete-geography research series. It does not infer units.
package main

import (
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const region = "Bangkok, Nonthaburi, Samut Prakan"
const dataset = "mwa_three_provinces_complete_geo_monthly"
const rawDataset = "mwa_three_provinces_complete_geo_raw_monthly"
const unverifiedUnit = "source_unit_unverified"
const source = "https://opendata.mwa.co.th/dataset/cus_consumption"

type key struct {
	year, month int
	province, amphur, tambon, class int
}

type period struct {
	year, month int
}

type monthly struct {
	total int64
	included, missingLower, unknownProvince, otherProvince int
}

type accumulator struct {
	seen map[key]bool
	months map[period]monthly
	raw int
}

func newAccumulator() *accumulator {
	return &accumulator{seen: make(map[key]bool), months: make(map[period]monthly)}
}

// code accepts numeric strings such as "01" and "10.0"; blank is unknown.
func code(s string) (int,error) {
	s=strings.TrimSpace(s)
	if s=="" { return 0,nil }
	f,err:=strconv.ParseFloat(s,64)
	if err!=nil || math.IsNaN(f) || math.IsInf(f,0) || f<1 || f>100000 || math.Trunc(f)!=f {
		return 0,fmt.Errorf("invalid positive integer code %q",s)
	}
	return int(f),nil
}

func (a *accumulator) read(r io.Reader, name string) error {
	cr:=csv.NewReader(r)
	h,err:=cr.Read()
	if err!=nil{return err}
	idx:=map[string]int{}
	for i,s:=range h {
		s=strings.ToLower(strings.TrimSpace(strings.TrimPrefix(s,"\ufeff")))
		if _,exists:=idx[s];exists{return fmt.Errorf("%s: duplicate header %q",name,s)}
		idx[s]=i
	}
	find:=func(names ...string)(int,error){
		for _,n:=range names { if i,ok:=idx[n];ok{return i,nil} }
		return 0,fmt.Errorf("%s: required column missing: %v",name,names)
	}
	required:=[][]string{
		{"period_year","data_yyyy"},
		{"period_month","data_mm"},
		{"province_code"}, {"amphur_code"},
		{"district_code","tambon_code"},
		{"class_group_code"}, {"consumption"},
	}
	cols:=make([]int,len(required))
	for i,names:=range required {
		cols[i],err=find(names...)
		if err!=nil{return err}
	}
	for line:=2;;line++ {
		rec,e:=cr.Read()
		if e==io.EOF{break}
		if e!=nil{return fmt.Errorf("%s row %d: %w",name,line,e)}
		var c [6]int
		for i:=range c {
			c[i],e=code(rec[cols[i]])
			if e!=nil{return fmt.Errorf("%s row %d: %w",name,line,e)}
		}
		y:=c[0]
		if y>=2400 && y<=2700{y-=543}
		if y<1900 || y>2200 || c[1]<1 || c[1]>12 || c[5]<1 || c[5]>8 {
			return fmt.Errorf("%s row %d: invalid year, month or category",name,line)
		}
		// In these source files every original consumption value is a nonnegative integer.
		v,e:=strconv.ParseInt(strings.TrimSpace(rec[cols[6]]),10,64)
		if e!=nil || v<0{return fmt.Errorf("%s row %d: expected a nonnegative integer consumption value",name,line)}
		k:=key{y,c[1],c[2],c[3],c[4],c[5]}
		if a.seen[k]{return fmt.Errorf("%s row %d: duplicate period/area/category",name,line)}
		a.seen[k]=true
		a.raw++
		p:=period{y,c[1]}
		m:=a.months[p]
		switch {
		case k.province==0:m.unknownProvince++
		case k.province!=10 && k.province!=11 && k.province!=12:m.otherProvince++
		case k.amphur==0 || k.tambon==0:m.missingLower++
		default:
			if v>int64(1<<63-1)-m.total{return fmt.Errorf("monthly total exceeds int64")}
			m.total+=v
			m.included++
		}
		a.months[p]=m
	}
	return nil
}

func (a *accumulator) periods() ([]period,error) {
	p:=make([]period,0,len(a.months))
	for k:=range a.months{p=append(p,k)}
	sort.Slice(p,func(i,j int)bool{return p[i].year*12+p[i].month<p[j].year*12+p[j].month})
	if len(p)<24{return nil,fmt.Errorf("need at least 24 months, got %d",len(p))}
	for i,k:=range p {
		if a.months[k].included==0{return nil,fmt.Errorf("no included observations in %04d-%02d",k.year,k.month)}
		if i>0 && k.year*12+k.month!=p[i-1].year*12+p[i-1].month+1{
			return nil,errors.New("gap in monthly periods")
		}
	}
	return p,nil
}

func (a *accumulator) write(w io.Writer, periods []period, unit string) error {
	cw:=csv.NewWriter(w)
	if err:=cw.Write([]string{"period","region","metric","value","unit","provenance","dataset","source_url"});err!=nil{return err}
	for _,p:=range periods {
		n:=a.months[p].total
		// Preserve exact integer m3; convert litres only after explicit source-unit confirmation.
		var val string
		metric, canonical, series := "water_consumption", "m3", dataset
        switch unit {
        case "m3":
            val = strconv.FormatInt(n,10)
        case "L":
            val = fmt.Sprintf("%d.%03d",n/1000,n%1000)
        case unverifiedUnit:
            // Preserve the original number. No physical unit is asserted.
            metric, canonical, series = "water_billed_raw", unverifiedUnit, rawDataset
            val = strconv.FormatInt(n,10)
        default:
            return fmt.Errorf("unknown source unit %q", unit)
        }
        if err:=cw.Write([]string{fmt.Sprintf("%04d-%02d-01",p.year,p.month),region,metric,val,canonical,"reported",series,source});err!=nil{return err}
	}
	cw.Flush()
	return cw.Error()
}

func run(args []string) error {
	fs:=flag.NewFlagSet("mwaaggregate",flag.ContinueOnError)
	unit:=fs.String("confirmed-unit","","Explicitly confirmed source unit: m3 or L. With neither flag, audit only.")
    raw:=fs.Bool("raw",false,"Preserve original billed values; unit remains unverified.")
	out:=fs.String("out","","canonical output (separate defaults for raw and confirmed units)")
	if err:=fs.Parse(args);err!=nil{return err}
	if len(fs.Args())==0{return errors.New("provide the MWA source CSV file paths")}
	if *unit!="" && *unit!="m3" && *unit!="L"{return errors.New("confirmed-unit must be m3 or L")}
    if *raw && *unit!=""{return errors.New("-raw and -confirmed-unit cannot be combined")}
    if *raw {
        *unit=unverifiedUnit
        if *out==""{*out="data/normalized/mwa-water-raw-monthly.csv"}
    }else if *out==""{*out="data/normalized/mwa-water-monthly.csv"}
	a:=newAccumulator()
	for _,path:=range fs.Args(){
		f,err:=os.Open(path)
		if err!=nil{return err}
		err=a.read(f,path)
		closeErr:=f.Close()
		if err!=nil{return err}
		if closeErr!=nil{return closeErr}
	}
	p,err:=a.periods()
	if err!=nil{return err}
	var included,unknown,other,missing int
	for _,m:=range a.months{
		included+=m.included;unknown+=m.unknownProvince;other+=m.otherProvince;missing+=m.missingLower
	}
	fmt.Printf("Raw rows: %d; months: %d; included: %d; excluded (other provinces: %d, unknown province: %d, missing lower codes: %d)\n",a.raw,len(p),included,other,unknown,missing)
	if *unit==""{
		fmt.Println("Audit only: no canonical CSV written. Use -raw to preserve unverified source units, or -confirmed-unit after obtaining explicit source confirmation.")
		return nil
	}
	if err=os.MkdirAll(filepath.Dir(*out),0755);err!=nil{return err}
	f,err:=os.CreateTemp(filepath.Dir(*out),".mwa-*.csv")
	if err!=nil{return err}
	defer os.Remove(f.Name())
	if err=a.write(f,p,*unit);err!=nil{f.Close();return err}
	if err=f.Close();err!=nil{return err}
	if err=os.Rename(f.Name(),*out);err!=nil{return err}
	if *raw {fmt.Printf("Wrote %d observations to %s (source unit UNVERIFIED)\n",len(p),*out)}else{fmt.Printf("Wrote %d observations to %s after user-confirmed source units\n",len(p),*out)}
	return nil
}

func main(){
	if err:=run(os.Args[1:]);err!=nil && !errors.Is(err,flag.ErrHelp){fmt.Fprintln(os.Stderr,err);os.Exit(1)}
}
