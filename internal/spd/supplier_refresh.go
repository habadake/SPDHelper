package spd

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"nimaime/spdhelper/internal/config"
)

const SupplierOrigin = "https://spdhw.cmic.com.cn"
const SupplierLoginPath = "/platformService/sys/login/"

// This is the platform's existing session re-login flow. Initial sign-in
// still goes through the original form with its captcha.
const supplierRefreshCheck = SupplierLoginPath + "4b6ec27060fa90959b20c24d6aa465f5"

func (s *SupplierSession) CanRefresh(account config.SupplierAccount) bool {
	return s.Tag != "" && account.Username != "" && account.Password != "" && s.UserCode() == account.Username
}

func supplierDigest(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}

// Match the original client's AES-CBC/PKCS#7 encoding of the login proof.
func supplierProof(account config.SupplierAccount, randomCode string) (string, error) {
	key := []byte(randomCode)
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", ErrUnavailable
	}
	plain := []byte(supplierDigest(account.Username + account.Password))
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	plain = append(plain, bytes.Repeat([]byte{byte(pad)}, pad)...)
	cipher.NewCBCEncrypter(block, key[:aes.BlockSize]).CryptBlocks(plain, plain)
	return hex.EncodeToString(plain), nil
}

// SupplierPOST signs exactly the JSON sent on the wire. The caller supplies
// an original platform path, without the local proxy prefix.
func SupplierPOST(ctx context.Context, path string, payload any) (*http.Request, error) {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return nil, ErrUnavailable
	}
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(payload); err != nil {
		return nil, err
	}
	body := bytes.TrimSuffix(buf.Bytes(), []byte{'\n'})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, SupplierOrigin+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", DefaultUserAgent)
	req.Header.Set("Content-Type", "application/json;charset=UTF-8")
	req.Header.Set("X-JS-HASH", supplierDigest(path+string(body)))
	req.Header.Set("Origin", SupplierOrigin)
	req.Header.Set("Referer", SupplierOrigin+"/spdhdi/")
	return req, nil
}

func (s *SupplierSession) reauthPost(ctx context.Context, client *http.Client, userAgent, path string, payload any) ([]byte, error) {
	req, err := SupplierPOST(ctx, path, payload)
	if err != nil {
		return nil, ErrUnavailable
	}
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	s.Authorize(req)
	res, err := client.Do(req)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return nil, ErrAuth
	}
	if res.StatusCode != http.StatusOK {
		return nil, ErrUnavailable
	}
	const limit = 2 << 20
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(body) > limit {
		return nil, ErrUnavailable
	}
	s.SetCookies(req.URL, res.Cookies())
	return body, nil
}

func (s *SupplierSession) Refresh(ctx context.Context, client *http.Client, account config.SupplierAccount, userAgent string) (*SupplierSession, error) {
	if !s.CanRefresh(account) {
		return nil, ErrAuth
	}
	// Keep challenge cookies private until both steps succeed.
	attempt := *s
	body, err := attempt.reauthPost(ctx, client, userAgent, supplierRefreshCheck, map[string]string{"userLoginCode": account.Username})
	if err != nil {
		return nil, err
	}
	var challenge struct {
		Code json.RawMessage `json:"code"`
		Data struct {
			Salt       string `json:"salt"`
			RandomCode string `json:"randomCode"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &challenge) != nil || challenge.Data.Salt == "" ||
		(string(challenge.Code) != "0" && string(challenge.Code) != `"0"`) {
		return nil, ErrAuth
	}
	proof, err := supplierProof(account, challenge.Data.RandomCode)
	if err != nil {
		return nil, err
	}
	payload := struct {
		UserLoginCode string `json:"userLoginCode"`
		Hash          string `json:"hash"`
		RCode         string `json:"rcode"`
		Passwd        string `json:"passwd"`
	}{account.Username, supplierDigest(account.Password + challenge.Data.Salt), challenge.Data.RandomCode, proof}
	body, err = attempt.reauthPost(ctx, client, userAgent, SupplierLoginPath+"login", payload)
	if err != nil {
		return nil, err
	}
	fresh := SupplierLogin(body)
	if fresh == nil || fresh.UserCode() != account.Username {
		return nil, ErrAuth
	}
	fresh.Cookies = attempt.Cookies
	fresh.FrameTag = s.BrowserTag()
	return fresh, nil
}
