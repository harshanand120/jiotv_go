package utils

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jiotv-go/jiotv_go/v3/internal/constants/headers"
	"github.com/jiotv-go/jiotv_go/v3/internal/constants/urls"
	"github.com/jiotv-go/jiotv_go/v3/pkg/store"
	"github.com/valyala/fasthttp"
)

// IOS_USER_AGENT is the user agent used for iOS (iPhone) JioTV API requests.
const IOS_USER_AGENT = "JioTV/6.0.3 (iPhone; iOS 17.0)"

// IOSCredentials holds the iOS session tokens (separate from the Android session).
type IOSCredentials struct {
	AccessToken             string
	RefreshToken            string
	SSOToken                string
	DeviceID                string
	UniqueID                string
	CRM                     string
	LastTokenRefreshTime    string
	LastSSOTokenRefreshTime string
}

// iosHeaders returns the common headers for iOS JioTV API calls.
func iosHeaders() map[string]string {
	return map[string]string{
		"appname":         "RJIL_JioTV",
		"os":              "ios",
		"devicetype":      "phone",
		"X-Application":   "jiotv",
		"X-Platform":      "ios_mobile",
		headers.UserAgent: IOS_USER_AGENT,
	}
}

// getStoreValue is a small helper that returns "" when a key is absent.
func getStoreValue(key string) string {
	v, err := store.Get(key)
	if err != nil {
		return ""
	}
	return v
}

// randomUUID generates a random RFC 4122 v4 UUID string.
func randomUUID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// randomDeviceID generates a 16-character hex device id for the iOS session,
// matching the format of the Android device id.
func randomDeviceID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return randomUUID()
	}
	return hex.EncodeToString(b)
}

// GetIOSCredentials returns the stored iOS session credentials. Legacy stores
// that predate the separate iOS device identity fall back to the shared values.
func GetIOSCredentials() (*IOSCredentials, error) {
	accessToken := getStoreValue("iosAccessToken")
	refreshToken := getStoreValue("iosRefreshToken")
	ssoToken := getStoreValue("iosSsoToken")
	if accessToken == "" && refreshToken == "" && ssoToken == "" {
		return nil, nil
	}
	deviceID := getStoreValue("iosDeviceId")
	if deviceID == "" {
		deviceID = GetDeviceID()
	}
	uniqueID := getStoreValue("iosUniqueId")
	if uniqueID == "" {
		uniqueID = getStoreValue("uniqueId")
	}
	crm := getStoreValue("iosCRM")
	if crm == "" {
		crm = getStoreValue("crm")
	}
	return &IOSCredentials{
		AccessToken:             accessToken,
		RefreshToken:            refreshToken,
		SSOToken:                ssoToken,
		DeviceID:                deviceID,
		UniqueID:                uniqueID,
		CRM:                     crm,
		LastTokenRefreshTime:    getStoreValue("iosLastTokenRefreshTime"),
		LastSSOTokenRefreshTime: getStoreValue("iosLastSSOTokenRefreshTime"),
	}, nil
}

// HasIOSCredentials reports whether an iOS session is stored.
func HasIOSCredentials() bool {
	creds, err := GetIOSCredentials()
	return err == nil && creds != nil && creds.AccessToken != ""
}

// WriteIOSCredentials stores the iOS session tokens.
func WriteIOSCredentials(creds *IOSCredentials) error {
	sets := map[string]string{
		"iosAccessToken":  creds.AccessToken,
		"iosRefreshToken": creds.RefreshToken,
		"iosSsoToken":     creds.SSOToken,
	}
	if creds.DeviceID != "" {
		sets["iosDeviceId"] = creds.DeviceID
	}
	if creds.UniqueID != "" {
		sets["iosUniqueId"] = creds.UniqueID
	}
	if creds.CRM != "" {
		sets["iosCRM"] = creds.CRM
	}
	if creds.LastTokenRefreshTime != "" {
		sets["iosLastTokenRefreshTime"] = creds.LastTokenRefreshTime
	} else {
		sets["iosLastTokenRefreshTime"] = strconv.FormatInt(time.Now().Unix(), 10)
	}
	if creds.LastSSOTokenRefreshTime != "" {
		sets["iosLastSSOTokenRefreshTime"] = creds.LastSSOTokenRefreshTime
	} else {
		sets["iosLastSSOTokenRefreshTime"] = strconv.FormatInt(time.Now().Unix(), 10)
	}
	return ExecuteBatchStoreOperations(BatchStoreOperations{Sets: sets})
}

// DeleteIOSCredentials removes the stored iOS session tokens.
func DeleteIOSCredentials() error {
	return ExecuteBatchStoreOperations(BatchStoreOperations{
		Deletes: []string{
			"iosAccessToken",
			"iosRefreshToken",
			"iosSsoToken",
			"iosDeviceId",
			"iosUniqueId",
			"iosCRM",
			"iosLastTokenRefreshTime",
			"iosLastSSOTokenRefreshTime",
		},
	})
}

// LoginSendOTPiOS sends an OTP using the iOS app flow (v2 loginotp/send).
func LoginSendOTPiOS(number string) (bool, error) {
	payload := map[string]string{
		"number": base64.StdEncoding.EncodeToString([]byte(number)),
	}
	url := "https://" + JIOTV_API_DOMAIN + "/userservice/apis/v2/loginotp/send"
	h := iosHeaders()
	h["Content-Type"] = headers.ContentTypeJSON
	client := GetRequestClient()
	resp, err := MakeJSONRequest(url, "POST", payload, h, client)
	if err != nil {
		return false, err
	}
	defer fasthttp.ReleaseResponse(resp)
	if resp.StatusCode() != fasthttp.StatusOK {
		return false, fmt.Errorf("request failed with status code: %d body: %s", resp.StatusCode(), resp.Body())
	}
	return true, nil
}

type iosDeviceInfo struct {
	ConsumptionDeviceName string          `json:"consumptionDeviceName"`
	Info                  iosDeviceDetail `json:"info"`
}

type iosDeviceDetail struct {
	Platform  iosDevicePlatform `json:"platform"`
	AndroidID string            `json:"androidId"`
	Type      string            `json:"type"`
	UUID      string            `json:"uuid"`
}

type iosDevicePlatform struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type iosVerifyRequest struct {
	Number     string        `json:"number"`
	OTP        string        `json:"otp"`
	DeviceInfo iosDeviceInfo `json:"deviceInfo"`
}

type iosLoginUser struct {
	SubscriberID string `json:"subscriberId"`
	Unique       string `json:"unique"`
}

type iosVerifyResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		AuthToken         string `json:"authToken"`
		TempToken         string `json:"tempToken"`
		RefreshToken      string `json:"refreshToken"`
		SSOToken          string `json:"ssoToken"`
		SessionAttributes struct {
			User iosLoginUser `json:"user"`
		} `json:"sessionAttributes"`
	} `json:"data"`
}

type iosExchangeResponse struct {
	AuthToken    string `json:"authToken"`
	RefreshToken string `json:"refreshToken"`
	UserID       string `json:"userId"`
	SubscriberID string `json:"subscriberId"`
}

// LoginVerifyOTPiOS verifies the OTP using the iOS app flow (v2 verify +
// v1 exchangetoken) and stores the resulting iOS session.
func LoginVerifyOTPiOS(number, otp string) (map[string]string, error) {
	encodedNumber := base64.StdEncoding.EncodeToString([]byte(number))
	deviceID := getStoreValue("iosDeviceId")
	if deviceID == "" {
		deviceID = randomDeviceID()
	}
	uniqueID := getStoreValue("iosUniqueId")
	if uniqueID == "" {
		uniqueID = randomUUID()
	}

	payload := iosVerifyRequest{
		Number: encodedNumber,
		OTP:    otp,
		DeviceInfo: iosDeviceInfo{
			ConsumptionDeviceName: "iPhone",
			Info: iosDeviceDetail{
				Platform:  iosDevicePlatform{Name: "iPhone", Version: "423"},
				AndroidID: deviceID,
				Type:      "iOS",
				UUID:      uniqueID,
			},
		},
	}
	verifyURL := "https://" + JIOTV_API_DOMAIN + "/userservice/apis/v2/loginotp/verify"
	h := iosHeaders()
	h["Content-Type"] = headers.ContentTypeJSON
	client := GetRequestClient()
	resp, err := MakeJSONRequest(verifyURL, "POST", payload, h, client)
	if err != nil {
		return nil, err
	}
	status := resp.StatusCode()
	body := append([]byte(nil), resp.Body()...)
	fasthttp.ReleaseResponse(resp)
	if status != fasthttp.StatusOK {
		return nil, fmt.Errorf("request failed with status code: %d body: %s", status, body)
	}
	var verifyResp iosVerifyResponse
	if err := json.Unmarshal(body, &verifyResp); err != nil {
		return nil, err
	}
	if verifyResp.Code != 0 && verifyResp.Code != 200 {
		return nil, fmt.Errorf("login failed: %s", verifyResp.Message)
	}

	tempToken := verifyResp.Data.TempToken
	accessToken := verifyResp.Data.AuthToken
	refreshToken := verifyResp.Data.RefreshToken
	subscriberID := verifyResp.Data.SessionAttributes.User.SubscriberID
	unique := verifyResp.Data.SessionAttributes.User.Unique
	if subscriberID == "" {
		subscriberID = getStoreValue("iosCRM")
	}
	if subscriberID == "" {
		subscriberID = getStoreValue("crm")
	}
	if unique == "" {
		unique = uniqueID
	} else {
		uniqueID = unique
	}
	ssoToken := verifyResp.Data.SSOToken
	if ssoToken == "" {
		ssoToken = getStoreValue("ssoToken")
	}

	if accessToken == "" {
		if tempToken == "" {
			return nil, fmt.Errorf("invalid OTP or empty token response")
		}
		// Exchange the temp token for a full iOS session.
		exchangeURL := "https://" + JIOTV_API_DOMAIN + "/userservice/apis/v1/loginotp/exchangetoken"
		eh := iosHeaders()
		eh["Content-Type"] = headers.ContentTypeJSON
		eh["subscriberid"] = subscriberID
		eh["deviceid"] = deviceID
		eh["ssotoken"] = ssoToken
		eh["accesstoken"] = tempToken
		exResp, exErr := MakeJSONRequest(exchangeURL, "POST", map[string]string{}, eh, client)
		if exErr != nil {
			return nil, exErr
		}
		exStatus := exResp.StatusCode()
		exBody := append([]byte(nil), exResp.Body()...)
		fasthttp.ReleaseResponse(exResp)
		if exStatus != fasthttp.StatusOK {
			return nil, fmt.Errorf("exchange token failed with status code: %d body: %s", exStatus, exBody)
		}
		var exchange iosExchangeResponse
		if err := json.Unmarshal(exBody, &exchange); err != nil {
			return nil, err
		}
		if exchange.AuthToken == "" {
			// Maybe wrapped in a data object (like other Jio APIs).
			var wrapped struct {
				Data iosExchangeResponse `json:"data"`
			}
			if err := json.Unmarshal(exBody, &wrapped); err == nil {
				exchange = wrapped.Data
			}
		}
		if exchange.AuthToken == "" {
			return nil, fmt.Errorf("exchange token returned empty authToken")
		}
		accessToken = exchange.AuthToken
		refreshToken = exchange.RefreshToken
		if exchange.SubscriberID != "" {
			subscriberID = exchange.SubscriberID
		}
	}

	if accessToken == "" {
		return nil, fmt.Errorf("invalid OTP")
	}

	now := strconv.FormatInt(time.Now().Unix(), 10)
	if err := WriteIOSCredentials(&IOSCredentials{
		AccessToken:             accessToken,
		RefreshToken:            refreshToken,
		SSOToken:                ssoToken,
		DeviceID:                deviceID,
		UniqueID:                uniqueID,
		CRM:                     subscriberID,
		LastTokenRefreshTime:    now,
		LastSSOTokenRefreshTime: now,
	}); err != nil {
		return nil, err
	}
	return map[string]string{
		"status":       "success",
		"platform":     "ios",
		"accessToken":  accessToken,
		"refreshToken": refreshToken,
		"ssoToken":     ssoToken,
		"crm":          subscriberID,
		"uniqueId":     uniqueID,
	}, nil
}

// RefreshIOSAccessToken refreshes the iOS access token using the refresh token.
// The refresh endpoint accepts the same request shape as the Android flow; the
// iOS platform headers are sent as well.
func RefreshIOSAccessToken() error {
	creds, err := GetIOSCredentials()
	if err != nil {
		return err
	}
	if creds == nil || creds.RefreshToken == "" {
		return fmt.Errorf("iOS refreshToken is empty")
	}
	deviceID := creds.DeviceID
	if deviceID == "" {
		deviceID = GetDeviceID()
	}
	requestBody, err := json.Marshal(map[string]string{
		"appName":      "RJIL_JioTV",
		"deviceId":     deviceID,
		"refreshToken": creds.RefreshToken,
	})
	if err != nil {
		return err
	}
	req := fasthttp.AcquireRequest()
	defer fasthttp.ReleaseRequest(req)
	req.SetRequestURI(urls.RefreshTokenURL)
	req.Header.SetMethod("POST")
	req.Header.Set("appname", "RJIL_JioTV")
	req.Header.Set(headers.DeviceType, headers.DeviceTypePhone)
	req.Header.Set(headers.VersionCode, "545")
	req.Header.Set(headers.OS, "ios")
	req.Header.Set(headers.ContentType, headers.ContentTypeJSONCharsetUTF8)
	req.Header.Set(headers.Host, urls.AuthMediaDomain)
	req.Header.Set(headers.UserAgent, IOS_USER_AGENT)
	if creds.AccessToken != "" {
		req.Header.Set(headers.AccessToken, creds.AccessToken)
	}
	req.SetBody(requestBody)
	resp := fasthttp.AcquireResponse()
	defer fasthttp.ReleaseResponse(resp)
	if err := GetRequestClient().Do(req, resp); err != nil {
		return err
	}
	if resp.StatusCode() != fasthttp.StatusOK {
		return fmt.Errorf("iOS accessToken refresh failed: status %d body: %s", resp.StatusCode(), resp.Body())
	}
	var response struct {
		AccessToken string `json:"authToken"`
	}
	if err := json.Unmarshal(resp.Body(), &response); err != nil {
		return err
	}
	if response.AccessToken == "" {
		return fmt.Errorf("iOS accessToken not found in refresh response")
	}
	creds.AccessToken = response.AccessToken
	creds.LastTokenRefreshTime = strconv.FormatInt(time.Now().Unix(), 10)
	return WriteIOSCredentials(creds)
}

// RefreshIOSSOToken refreshes the iOS SSO token (same endpoint as Android).
func RefreshIOSSOToken() error {
	creds, err := GetIOSCredentials()
	if err != nil {
		return err
	}
	if creds == nil || creds.SSOToken == "" {
		return fmt.Errorf("iOS ssoToken is empty")
	}
	uniqueID := creds.UniqueID
	if uniqueID == "" {
		uniqueID = getStoreValue("uniqueId")
	}
	deviceID := creds.DeviceID
	if deviceID == "" {
		deviceID = GetDeviceID()
	}
	req := fasthttp.AcquireRequest()
	defer fasthttp.ReleaseRequest(req)
	req.SetRequestURI(urls.RefreshSSOTokenURL)
	req.Header.SetMethod("GET")
	req.Header.Set(headers.DeviceType, headers.DeviceTypePhone)
	req.Header.Set(headers.VersionCode, "545")
	req.Header.Set(headers.OS, "ios")
	req.Header.Set(headers.Host, urls.TVMediaDomain)
	req.Header.Set(headers.UserAgent, IOS_USER_AGENT)
	req.Header.Set("ssoToken", creds.SSOToken)
	req.Header.Set("uniqueid", uniqueID)
	req.Header.Set("deviceid", deviceID)
	resp := fasthttp.AcquireResponse()
	defer fasthttp.ReleaseResponse(resp)
	if err := GetRequestClient().Do(req, resp); err != nil {
		return err
	}
	if resp.StatusCode() != fasthttp.StatusOK {
		return fmt.Errorf("iOS ssoToken refresh failed: status %d body: %s", resp.StatusCode(), resp.Body())
	}
	var response struct {
		SSOToken string `json:"ssoToken"`
	}
	if err := json.Unmarshal(resp.Body(), &response); err != nil {
		return err
	}
	if response.SSOToken == "" {
		return fmt.Errorf("iOS ssoToken not found in refresh response")
	}
	creds.SSOToken = response.SSOToken
	creds.LastSSOTokenRefreshTime = strconv.FormatInt(time.Now().Unix(), 10)
	return WriteIOSCredentials(creds)
}

// IsIOSAbsent is a convenience helper for templates/logic.
func IsIOSAbsent() bool {
	return strings.TrimSpace(getStoreValue("iosAccessToken")) == ""
}
