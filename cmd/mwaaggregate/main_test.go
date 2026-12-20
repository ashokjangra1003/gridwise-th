package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestHeadersAndScope(t *testing.T){
	old:="PERIOD_YEAR,PERIOD_MONTH,PROVINCE_CODE,AMPHUR_CODE,DISTRICT_CODE,CLASS_GROUP_CODE,CONSUMPTION\n2565,01,10,01,02,1,150\n2565,01,11,01,01,2,100\n2565,01,13,01,01,1,999\n"
	newData:="data_yyyy, data_mm, province_code, amphur_code, tambon_code, class_group_code, consumption\n2565,2,12.0,1.0,1.0,1,200\n2565,2,10.0,1.0,,2,3\n2565,2,,,,1,4\n"
	a:=newAccumulator()
	if err:=a.read(strings.NewReader(old),"old");err!=nil{t.Fatal(err)}
	if err:=a.read(strings.NewReader(newData),"new");err!=nil{t.Fatal(err)}
	j:=a.months[period{2022,1}]; f:=a.months[period{2022,2}]
	if a.raw!=6||j.total!=250||j.included!=2||j.otherProvince!=1||f.total!=200||f.missingLower!=1||f.unknownProvince!=1{t.Fatalf("unexpected %+v %+v",j,f)}
	var b bytes.Buffer
	if err:=a.write(&b,[]period{{2022,1}},"m3");err!=nil{t.Fatal(err)}
	if !strings.Contains(b.String(),"water_consumption,250,m3,reported"){t.Fatal(b.String())}
}

func TestDuplicate(t *testing.T){
	csv:="data_yyyy,data_mm,province_code,amphur_code,tambon_code,class_group_code,consumption\n2568,1,10,01,01,1,1\n2568,1,10.0,1,1,1,2\n"
	a:=newAccumulator()
	if err:=a.read(strings.NewReader(csv),"duplicate");err==nil{t.Fatal("duplicate accepted")}
}

func TestNegative(t *testing.T){
	csv:="data_yyyy,data_mm,province_code,amphur_code,tambon_code,class_group_code,consumption\n2568,1,10,1,1,1,-1\n"
	a:=newAccumulator()
	if err:=a.read(strings.NewReader(csv),"negative");err==nil{t.Fatal("negative accepted")}
}
