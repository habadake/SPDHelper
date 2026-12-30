package server

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const (
	soap11       = "http://schemas.xmlsoap.org/soap/envelope/"
	soap12       = "http://www.w3.org/2003/05/soap-envelope"
	wsdlSOAP11   = "http://schemas.xmlsoap.org/wsdl/soap/"
	wsdlSOAP12   = "http://schemas.xmlsoap.org/wsdl/soap12/"
	hrpNamespace = "http://service.hrp.apis.spd.gyqx/"
)

type soapBinding struct {
	envelope  string
	namespace string
	action    string
	wrapper   string
	params    []xml.Name
}

type soapSchema struct {
	Attrs     []xml.Attr `xml:",any,attr"`
	Namespace string     `xml:"targetNamespace,attr"`
	Form      string     `xml:"elementFormDefault,attr"`
	Imports   []struct {
		Location string `xml:"schemaLocation,attr"`
	} `xml:"import"`
	Elements []struct {
		Name string          `xml:"name,attr"`
		Type string          `xml:"type,attr"`
		Body soapComplexType `xml:"complexType"`
	} `xml:"element"`
	Types []soapComplexType `xml:"complexType"`
}

type soapComplexType struct {
	Name   string `xml:"name,attr"`
	Params []struct {
		Name string `xml:"name,attr"`
		Form string `xml:"form,attr"`
	} `xml:"sequence>element"`
}

type soapWSDL struct {
	XMLName   xml.Name   `xml:"http://schemas.xmlsoap.org/wsdl/ definitions"`
	Attrs     []xml.Attr `xml:",any,attr"`
	Namespace string     `xml:"targetNamespace,attr"`
	Imports   []struct {
		Location string `xml:"location,attr"`
	} `xml:"import"`
	Schemas  []soapSchema `xml:"types>schema"`
	Messages []struct {
		Name  string `xml:"name,attr"`
		Parts []struct {
			Element string `xml:"element,attr"`
		} `xml:"part"`
	} `xml:"message"`
	PortTypes []struct {
		Name       string `xml:"name,attr"`
		Operations []struct {
			Name  string `xml:"name,attr"`
			Input struct {
				Message string `xml:"message,attr"`
			} `xml:"input"`
		} `xml:"operation"`
	} `xml:"portType"`
	Bindings []struct {
		Type       string                     `xml:"type,attr"`
		Binding    struct{ XMLName xml.Name } `xml:"binding"`
		Operations []struct {
			Name string `xml:"name,attr"`
			SOAP struct {
				Action string `xml:"soapAction,attr"`
			} `xml:"operation"`
		} `xml:"operation"`
	} `xml:"binding"`
}

var soapXMLName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)

func soapQualifiedName(qualified string, scopes ...[]xml.Attr) xml.Name {
	prefix, name, hasPrefix := strings.Cut(qualified, ":")
	if !hasPrefix {
		return xml.Name{Local: qualified}
	}
	for _, attrs := range scopes {
		for _, attr := range attrs {
			if attr.Name.Space == "xmlns" && attr.Name.Local == prefix {
				return xml.Name{Space: attr.Value, Local: name}
			}
		}
	}
	return xml.Name{Local: name}
}

func soapDefinitionAddress(base *url.URL, location string) *url.URL {
	if location == "" {
		return nil
	}
	address, err := base.Parse(location)
	if err != nil || address.User != nil || (address.Scheme != "http" && address.Scheme != "https") {
		return nil
	}
	if !strings.EqualFold(address.Host, base.Host) || address.Scheme != base.Scheme {
		// SPD can publish split definitions with an internal host in the import URL.
		// Fetch query-based definitions for this service through the configured address.
		if address.EscapedPath() != base.EscapedPath() || address.RawQuery == "" {
			return nil
		}
		address.Scheme, address.Host = base.Scheme, base.Host
	}
	address.Fragment, address.RawFragment = "", ""
	return address
}

type soapWSDLSource struct {
	wsdl soapWSDL
	url  *url.URL
}

func loadSOAPWSDLs(ctx context.Context, client *http.Client, address *url.URL) ([]soapWSDLSource, error) {
	queue := []*url.URL{address}
	seen := map[string]bool{address.String(): true}
	var sources []soapWSDLSource
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		raw, err := getSOAPDefinition(ctx, client, next)
		if err != nil {
			return nil, err
		}
		var wsdl soapWSDL
		if xml.Unmarshal(raw, &wsdl) != nil {
			return nil, fmt.Errorf("SPD WSDL 格式无效")
		}
		sources = append(sources, soapWSDLSource{wsdl, next})
		for _, imported := range wsdl.Imports {
			ref := soapDefinitionAddress(next, imported.Location)
			if ref == nil || seen[ref.String()] {
				continue
			}
			if len(seen) >= 16 {
				return nil, fmt.Errorf("SPD WSDL 引用的服务定义过多")
			}
			seen[ref.String()] = true
			queue = append(queue, ref)
		}
	}
	return sources, nil
}

func loadSOAPSchemas(ctx context.Context, client *http.Client, sources []soapWSDLSource) ([]soapSchema, error) {
	type schemaSource struct {
		schema soapSchema
		url    *url.URL
	}
	var queue []schemaSource
	var schemas []soapSchema
	seen := make(map[string]bool)
	for _, source := range sources {
		seen[source.url.String()] = true
		for _, schema := range source.wsdl.Schemas {
			schema.Attrs = append(schema.Attrs, source.wsdl.Attrs...)
			queue = append(queue, schemaSource{schema, source.url})
			schemas = append(schemas, schema)
		}
	}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		for _, imported := range next.schema.Imports {
			address := soapDefinitionAddress(next.url, imported.Location)
			if address == nil || seen[address.String()] {
				continue
			}
			if len(seen) >= 16 {
				return nil, fmt.Errorf("SPD WSDL 引用的结构定义过多")
			}
			seen[address.String()] = true
			raw, err := getSOAPDefinition(ctx, client, address)
			if err != nil {
				return nil, err
			}
			var schema soapSchema
			if xml.Unmarshal(raw, &schema) != nil {
				return nil, fmt.Errorf("SPD WSDL 的结构定义无效")
			}
			schemas = append(schemas, schema)
			queue = append(queue, schemaSource{schema, address})
		}
	}
	return schemas, nil
}

func getSOAPDefinition(ctx context.Context, client *http.Client, address *url.URL) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("SPD WSDL 地址无效")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("无法读取 SPD WSDL，请检查服务地址和网络")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("读取 SPD WSDL 失败（HTTP %d）", resp.StatusCode)
	}
	return readSOAPBody(resp.Body, 4<<20)
}

func resolveSOAPBinding(ctx context.Context, client *http.Client, address *url.URL, operation string) (soapBinding, error) {
	sources, err := loadSOAPWSDLs(ctx, client, address)
	if err != nil {
		return soapBinding{}, err
	}
	var binding soapBinding
	var portType xml.Name
	for _, source := range sources {
		for _, candidate := range source.wsdl.Bindings {
			var envelope string
			switch candidate.Binding.XMLName.Space {
			case wsdlSOAP11:
				envelope = soap11
			case wsdlSOAP12:
				envelope = soap12
			default:
				continue
			}
			for _, op := range candidate.Operations {
				if op.Name == operation && (binding.envelope == "" || envelope == soap11) {
					binding.envelope, binding.action = envelope, op.SOAP.Action
					portType = soapQualifiedName(candidate.Type, source.wsdl.Attrs)
				}
			}
		}
	}
	if binding.envelope == "" {
		return soapBinding{}, fmt.Errorf("SPD WSDL 未公布 %s 接口", operation)
	}

	wrapper := soapRequestElement(sources, portType, operation)
	if !soapXMLName.MatchString(wrapper.Local) {
		return soapBinding{}, fmt.Errorf("SPD WSDL 中 %s 的请求报文定义无效", operation)
	}
	schemas, err := loadSOAPSchemas(ctx, client, sources)
	if err != nil {
		return soapBinding{}, err
	}
	for _, schema := range schemas {
		if wrapper.Space != "" && schema.Namespace != wrapper.Space {
			continue
		}
		for _, element := range schema.Elements {
			if element.Name != wrapper.Local {
				continue
			}
			body, paramNamespace, form := element.Body, schema.Namespace, schema.Form
			if element.Type != "" {
				typeName := soapQualifiedName(element.Type, schema.Attrs)
				body, paramNamespace, form = findSOAPComplexType(schemas, typeName, schema.Namespace)
			}
			if len(body.Params) != 1 || !soapXMLName.MatchString(body.Params[0].Name) {
				continue
			}
			binding.namespace, binding.wrapper = schema.Namespace, wrapper.Local
			param := body.Params[0]
			name := xml.Name{Local: param.Name}
			if param.Form == "qualified" || (param.Form == "" && form == "qualified") {
				name.Space = paramNamespace
			}
			binding.params = []xml.Name{name}
			return binding, nil
		}
	}
	return soapBinding{}, fmt.Errorf("SPD WSDL 中 %s 缺少单参数请求定义", operation)
}

func soapRequestElement(sources []soapWSDLSource, portType xml.Name, operation string) xml.Name {
	var messageName xml.Name
	for _, source := range sources {
		if portType.Space != "" && source.wsdl.Namespace != portType.Space {
			continue
		}
		for _, port := range source.wsdl.PortTypes {
			if port.Name != portType.Local {
				continue
			}
			for _, op := range port.Operations {
				if op.Name == operation {
					messageName = soapQualifiedName(op.Input.Message, source.wsdl.Attrs)
				}
			}
		}
	}
	for _, source := range sources {
		if messageName.Space != "" && source.wsdl.Namespace != messageName.Space {
			continue
		}
		for _, message := range source.wsdl.Messages {
			if message.Name == messageName.Local && len(message.Parts) == 1 {
				return soapQualifiedName(message.Parts[0].Element, source.wsdl.Attrs)
			}
		}
	}
	return xml.Name{}
}

func findSOAPComplexType(schemas []soapSchema, name xml.Name, namespace string) (soapComplexType, string, string) {
	if name.Space != "" {
		namespace = name.Space
	}
	for _, schema := range schemas {
		if schema.Namespace != namespace {
			continue
		}
		for _, body := range schema.Types {
			if body.Name == name.Local {
				return body, schema.Namespace, schema.Form
			}
		}
	}
	return soapComplexType{}, "", ""
}

func (b soapBinding) requestBody(args []string) ([]byte, error) {
	if len(args) != len(b.params) {
		return nil, fmt.Errorf("SOAP 参数数量与服务定义不符")
	}
	var body bytes.Buffer
	body.WriteString(xml.Header)
	encoder := xml.NewEncoder(&body)
	envelope := xml.StartElement{Name: xml.Name{Space: b.envelope, Local: "Envelope"}}
	wrapper := xml.StartElement{Name: xml.Name{Space: b.namespace, Local: b.wrapper}}
	content := xml.StartElement{Name: xml.Name{Space: b.envelope, Local: "Body"}}
	for _, start := range []xml.StartElement{envelope, content, wrapper} {
		if err := encoder.EncodeToken(start); err != nil {
			return nil, err
		}
	}
	for i, name := range b.params {
		start := xml.StartElement{Name: name}
		if name.Space == "" {
			start.Attr = []xml.Attr{{Name: xml.Name{Local: "xmlns"}, Value: ""}}
		}
		if err := encoder.EncodeElement(args[i], start); err != nil {
			return nil, err
		}
	}
	for _, start := range []xml.StartElement{wrapper, content, envelope} {
		if err := encoder.EncodeToken(start.End()); err != nil {
			return nil, err
		}
	}
	if err := encoder.Flush(); err != nil {
		return nil, err
	}
	return body.Bytes(), nil
}

func (api soapInterface) sendSOAP(ctx context.Context, wsdlURL, hrpURL string, args []string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, soapCallTimeout)
	defer cancel()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	endpoint := hrpURL
	binding := soapBinding{
		envelope: soap11, namespace: hrpNamespace, wrapper: "spdApiServer",
		params: []xml.Name{{Local: "arg0"}, {Local: "arg1"}},
	}
	if !api.HRP {
		address, err := url.Parse(wsdlURL)
		if err != nil || address.Host == "" {
			return "", fmt.Errorf("请在配置中设置 SPD WSDL 地址")
		}
		binding, err = resolveSOAPBinding(ctx, client, address, api.ID)
		if err != nil {
			return "", err
		}
		address.RawQuery, address.ForceQuery = "", false
		endpoint = address.String()
	}
	body, err := binding.requestBody(args)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil || req.URL.Host == "" {
		return "", fmt.Errorf("SOAP 服务地址无效")
	}
	if binding.envelope == soap12 {
		req.Header.Set("Content-Type", "application/soap+xml; charset=utf-8; action="+strconv.Quote(binding.action))
	} else {
		req.Header.Set("Content-Type", "text/xml; charset=utf-8")
		req.Header.Set("SOAPAction", strconv.Quote(binding.action))
		if api.HRP {
			req.Header.Set("SOAPAction", "")
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("SOAP 请求超时")
		}
		return "", fmt.Errorf("SOAP 请求失败，请检查服务地址和网络")
	}
	defer resp.Body.Close()
	raw, err := readSOAPBody(resp.Body, 64<<20)
	if err != nil {
		return "", err
	}
	return parseSOAPResponse(raw, resp.StatusCode)
}

func readSOAPBody(source io.Reader, limit int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(source, limit+1))
	if err != nil {
		return nil, fmt.Errorf("读取 SOAP 响应失败")
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("SOAP 响应超过大小限制，请缩小查询范围")
	}
	return body, nil
}

func parseSOAPResponse(raw []byte, status int) (string, error) {
	var response struct {
		XMLName xml.Name `xml:"Envelope"`
		Body    struct {
			Fault *struct {
				Message string `xml:"faultstring"`
				Reason  string `xml:"Reason>Text"`
			} `xml:"Fault"`
			Response struct {
				Return string `xml:"return"`
				Result string `xml:",any"`
			} `xml:",any"`
		} `xml:"Body"`
	}
	err := xml.Unmarshal(raw, &response)
	if err == nil && response.Body.Fault != nil {
		fault := response.Body.Fault
		return "", fmt.Errorf("SOAP 调用失败：%s", strings.TrimSpace(fault.Message+fault.Reason))
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("SOAP 服务返回 HTTP %d", status)
	}
	if err != nil || (response.XMLName.Space != soap11 && response.XMLName.Space != soap12) {
		return "", fmt.Errorf("SOAP 响应格式无效")
	}
	result := response.Body.Response.Return
	if result == "" {
		result = response.Body.Response.Result
	}
	if strings.TrimSpace(result) == "" {
		return "", fmt.Errorf("SOAP 响应缺少返回值")
	}
	return result, nil
}
