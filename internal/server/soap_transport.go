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
	Namespace string `xml:"targetNamespace,attr"`
	Form      string `xml:"elementFormDefault,attr"`
	Imports   []struct {
		Location string `xml:"schemaLocation,attr"`
	} `xml:"import"`
	Elements []struct {
		Name   string `xml:"name,attr"`
		Params []struct {
			Name string `xml:"name,attr"`
			Form string `xml:"form,attr"`
		} `xml:"complexType>sequence>element"`
	} `xml:"element"`
}

type soapWSDL struct {
	XMLName  xml.Name     `xml:"http://schemas.xmlsoap.org/wsdl/ definitions"`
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

func soapLocalName(qualified string) string {
	_, name, hasPrefix := strings.Cut(qualified, ":")
	if hasPrefix {
		return name
	}
	return qualified
}

func loadSOAPSchemas(ctx context.Context, client *http.Client, base *url.URL, schemas []soapSchema) ([]soapSchema, error) {
	type schemaSource struct {
		schema soapSchema
		url    *url.URL
	}
	queue := make([]schemaSource, 0, len(schemas))
	for _, schema := range schemas {
		queue = append(queue, schemaSource{schema, base})
	}
	seen := map[string]bool{base.String(): true}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		for _, imported := range next.schema.Imports {
			if imported.Location == "" {
				continue
			}
			address, err := next.url.Parse(imported.Location)
			if err != nil || !strings.EqualFold(address.Host, base.Host) || address.Scheme != base.Scheme || address.User != nil {
				continue
			}
			if seen[address.String()] {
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
	raw, err := getSOAPDefinition(ctx, client, address)
	if err != nil {
		return soapBinding{}, err
	}
	var wsdl soapWSDL
	if xml.Unmarshal(raw, &wsdl) != nil {
		return soapBinding{}, fmt.Errorf("SPD WSDL 格式无效")
	}
	var binding soapBinding
	var portType string
	for _, candidate := range wsdl.Bindings {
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
				portType = soapLocalName(candidate.Type)
			}
		}
	}
	if binding.envelope == "" {
		return soapBinding{}, fmt.Errorf("SPD WSDL 未公布 %s 接口", operation)
	}
	var messageName string
	for _, port := range wsdl.PortTypes {
		if port.Name != portType {
			continue
		}
		for _, op := range port.Operations {
			if op.Name == operation {
				messageName = soapLocalName(op.Input.Message)
			}
		}
	}
	for _, message := range wsdl.Messages {
		if message.Name == messageName && len(message.Parts) == 1 {
			binding.wrapper = soapLocalName(message.Parts[0].Element)
		}
	}
	if !soapXMLName.MatchString(binding.wrapper) {
		return soapBinding{}, fmt.Errorf("SPD WSDL 中 %s 的请求报文定义无效", operation)
	}
	schemas, err := loadSOAPSchemas(ctx, client, address, wsdl.Schemas)
	if err != nil {
		return soapBinding{}, err
	}
	for _, schema := range schemas {
		for _, element := range schema.Elements {
			if element.Name != binding.wrapper || len(element.Params) != 1 || !soapXMLName.MatchString(element.Params[0].Name) {
				continue
			}
			binding.namespace = schema.Namespace
			param := element.Params[0]
			name := xml.Name{Local: param.Name}
			if param.Form == "qualified" || (param.Form == "" && schema.Form == "qualified") {
				name.Space = schema.Namespace
			}
			binding.params = []xml.Name{name}
			return binding, nil
		}
	}
	return soapBinding{}, fmt.Errorf("SPD WSDL 中 %s 缺少单参数请求定义", operation)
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
