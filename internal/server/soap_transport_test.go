package server

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSPDCallWithImportedWSDL(t *testing.T) {
	const payload = `{"unique_code":"test&code"}`
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path != "/spd/service/ws":
			http.NotFound(w, r)
		case r.Method == http.MethodGet && r.URL.RawQuery == "wsdl":
			fmt.Fprint(w, `<definitions xmlns="http://schemas.xmlsoap.org/wsdl/" xmlns:api="urn:spd:interface"
 xmlns:soap="http://schemas.xmlsoap.org/wsdl/soap/" targetNamespace="urn:spd:service">
 <import namespace="urn:spd:interface" location="http://backend.invalid:8080/spd/service/ws?wsdl=IForHisWebService.wsdl"/>
 <binding name="hisWsSoapBinding" type="api:IForHisWebService"><soap:binding/>
  <operation name="SPI101"><soap:operation soapAction=""/><input><soap:body use="literal"/></input></operation>
 </binding>
</definitions>`)
		case r.Method == http.MethodGet && r.URL.RawQuery == "wsdl=IForHisWebService.wsdl":
			fmt.Fprint(w, `<definitions xmlns="http://schemas.xmlsoap.org/wsdl/" xmlns:api="urn:spd:interface"
 xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:spd:interface">
 <types><xs:schema targetNamespace="urn:spd:interface" xmlns:tns="urn:spd:interface" elementFormDefault="unqualified">
  <xs:element name="SPI101" type="tns:SPI101"/>
  <xs:complexType name="SPI101"><xs:sequence><xs:element minOccurs="0" name="arg0" type="xs:string"/></xs:sequence></xs:complexType>
 </xs:schema></types>
 <message name="SPI101"><part name="parameters" element="api:SPI101"/></message>
 <portType name="IForHisWebService"><operation name="SPI101"><input message="api:SPI101"/></operation></portType>
</definitions>`)
		case r.Method == http.MethodPost && r.URL.RawQuery == "":
			var request struct {
				XMLName xml.Name `xml:"Envelope"`
				Body    struct {
					Operation struct {
						XMLName xml.Name
						Arg     struct {
							XMLName xml.Name
							Value   string `xml:",chardata"`
						} `xml:"arg0"`
					} `xml:",any"`
				} `xml:"Body"`
			}
			if err := xml.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Errorf("decode SPD request: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			op := request.Body.Operation
			if request.XMLName.Space != soap11 || op.XMLName != (xml.Name{Space: "urn:spd:interface", Local: "SPI101"}) ||
				op.Arg.XMLName != (xml.Name{Local: "arg0"}) || op.Arg.Value != payload || r.Header.Get("SOAPAction") != `""` {
				t.Errorf("unexpected SPD request: %+v", request)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			fmt.Fprint(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><SPI101Response><return>{"code":0}</return></SPI101Response></s:Body></s:Envelope>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	got, err := (soapInterface{ID: "SPI101"}).sendSOAP(context.Background(), upstream.URL+"/spd/service/ws?wsdl", "", []string{payload})
	if err != nil || got != `{"code":0}` {
		t.Fatalf("SPI101 returned %q, %v", got, err)
	}
}
