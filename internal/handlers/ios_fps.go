package handlers

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jiotv-go/jiotv_go/v3/internal/config"
	internalUtils "github.com/jiotv-go/jiotv_go/v3/internal/utils"
	"github.com/jiotv-go/jiotv_go/v3/pkg/store"
	"github.com/jiotv-go/jiotv_go/v3/pkg/utils"
)

const (
	iosAPIDomain  = "jiotvapi.media.jio.com"
	iosCDNBaseURL = "https://jiotvioslive.cdn.jio.com"
	iosUserAgent  = utils.IOS_USER_AGENT
	iosPlaybackUA = "AppleCoreMedia/1.0.0.24C101 (iPhone; U; CPU OS 27_3_1 like Mac OS X; en_us)"
)

type iosFPSSession struct {
	Channel  string
	HDNEA    string
	FPSKey   string
	CertB64  string
	BasePath string
	Created  time.Time
}

var (
	iosFPSSessionMu  sync.Mutex
	iosFPSSessions   = make(map[string]*iosFPSSession)
	iosFPSSessionTTL = 6 * time.Hour
)

func newIOSSessionID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func getIOSFPSSession(sid string) *iosFPSSession {
	iosFPSSessionMu.Lock()
	defer iosFPSSessionMu.Unlock()
	s, ok := iosFPSSessions[sid]
	if !ok {
		return nil
	}
	if time.Since(s.Created) > iosFPSSessionTTL {
		delete(iosFPSSessions, sid)
		return nil
	}
	return s
}

func storeIOSFPSSession(s *iosFPSSession) string {
	sid := newIOSSessionID()
	s.Created = time.Now()
	iosFPSSessionMu.Lock()
	defer iosFPSSessionMu.Unlock()
	// Opportunistically drop expired sessions.
	for k, v := range iosFPSSessions {
		if time.Since(v.Created) > iosFPSSessionTTL {
			delete(iosFPSSessions, k)
		}
	}
	iosFPSSessions[sid] = s
	return sid
}

func storeGetString(key string) string {
	v, err := store.Get(key)
	if err != nil {
		return ""
	}
	return v
}

type iosFPSInfo struct {
	Result   string `json:"result"`
	FPSKey   string `json:"fpsKey"`
	FPSToken string `json:"fpsToken"`
}

type iosGetURLResponse struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	FPS     *iosFPSInfo `json:"fps"`
}

func iosAPIHeaders() map[string]string {
	return map[string]string{
		"User-Agent":    iosUserAgent,
		"X-Application": "jiotv",
		"X-Platform":    "ios_mobile",
		"appname":       "RJIL_JioTV",
		"os":            "ios",
		"devicetype":    "phone",
	}
}

// iosGetFPS calls the iOS-fingerprinted playback API and returns the fps block.
func iosGetFPS(channelID string) (*iosFPSInfo, error) {
	creds, err := utils.GetIOSCredentials()
	if err != nil {
		return nil, err
	}
	if creds == nil || creds.AccessToken == "" {
		return nil, fmt.Errorf("iOS session not logged in")
	}
	sso := creds.SSOToken
	if sso == "" {
		sso = storeGetString("ssoToken")
	}
	crm := creds.CRM
	if crm == "" {
		crm = storeGetString("crm")
	}
	uniqueID := creds.UniqueID
	if uniqueID == "" {
		uniqueID = storeGetString("uniqueId")
	}
	deviceID := creds.DeviceID
	if deviceID == "" {
		deviceID = utils.GetDeviceID()
	}
	form := url.Values{}
	form.Set("channel_id", channelID)
	form.Set("stream_type", "Seek")
	form.Set("begin", fmt.Sprintf("%d", time.Now().UnixMilli()))
	form.Set("srno", time.Now().Format("20060102150405"))

	req, err := http.NewRequest(http.MethodPost, "https://"+iosAPIDomain+"/playback/apis/v1.1/geturl?langId=6", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	for k, v := range iosAPIHeaders() {
		req.Header.Set(k, v)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("appkey", "NzNiMDhlYzQyNjJm")
	req.Header.Set("channel_id", channelID)
	req.Header.Set("crmid", crm)
	req.Header.Set("userId", crm)
	req.Header.Set("subscriberId", crm)
	req.Header.Set("deviceId", deviceID)
	req.Header.Set("devicetype", "phone")
	req.Header.Set("isott", "false")
	req.Header.Set("languageId", "6")
	req.Header.Set("lbcookie", "1")
	req.Header.Set("os", "ios")
	req.Header.Set("osVersion", "17.0")
	req.Header.Set("uniqueId", uniqueID)
	req.Header.Set("usergroup", "tvYR7NSNn7rymo3F")
	req.Header.Set("versionCode", "545")
	req.Header.Set("accessToken", creds.AccessToken)
	req.Header.Set("ssotoken", sso)
	req.Header.Set("X-AccessToken", creds.AccessToken)

	resp, err := newGatewayHTTPClient("").Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("iOS geturl status %d: %s", resp.StatusCode, string(body))
	}
	var parsed iosGetURLResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	if parsed.FPS == nil || parsed.FPS.Result == "" {
		return nil, fmt.Errorf("iOS geturl returned no fps block")
	}
	return parsed.FPS, nil
}

func parseHDNEAFromURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return u.Query().Get("__hdnea__")
}

// IOSOpenHandler creates an iOS FPSLive session for a channel.
func IOSOpenHandler(c *fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "no-store")
	channelID := c.Params("id")
	if channelID == "" {
		channelID = c.Query("channel")
	}
	if channelID == "" {
		return internalUtils.BadRequestError(c, "channel id is required")
	}
	if err := EnsureFreshTokensIOS(); err != nil {
		utils.SafeLogf("IOS open: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": err.Error(), "code": "ios_login_required",
		})
	}
	fps, err := iosGetFPS(channelID)
	if err != nil {
		utils.Log.Printf("IOS open failed: %v", err)
		if strings.Contains(err.Error(), "no fps block") {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error":   "This channel does not have an Apple HLS/FairPlay stream in the Jio iOS API. Use Widevine mode.",
				"code":    "fairplay_unavailable",
				"message": "This channel does not have an Apple HLS/FairPlay stream. Switch to Widevine mode.",
			})
		}
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{
			"error": err.Error(), "code": "ios_open_failed",
		})
	}
	u, err := url.Parse(fps.Result)
	if err != nil {
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"error": err.Error()})
	}
	basePath := u.Path
	if i := strings.LastIndex(basePath, "/"); i >= 0 {
		basePath = basePath[:i+1]
	}
	sid := storeIOSFPSSession(&iosFPSSession{
		Channel:  channelID,
		HDNEA:    parseHDNEAFromURL(fps.Result),
		FPSKey:   fps.FPSKey,
		CertB64:  fps.FPSToken,
		BasePath: basePath,
	})
	utils.Log.Printf("IOS open channel %s sid %s (hdnea=%d)", channelID, sid, len(parseHDNEAFromURL(fps.Result)))
	return c.JSON(fiber.Map{
		"sid":      sid,
		"manifest": "/ios/" + sid + "/index.m3u8",
		"license":  "/ios/" + sid + "/key",
		"cert":     "/ios/" + sid + "/cert",
	})
}

// IOSPlayerHandler renders the FairPlay player for a channel.
func IOSPlayerHandler(c *fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "no-store")
	if !utils.HasIOSCredentials() {
		return c.Redirect("/play/"+c.Params("id")+"?mode=widevine", fiber.StatusFound)
	}
	return c.Render("views/player_ios", fiber.Map{
		"ChannelID": c.Params("id"),
	})
}

// IOSCertHandler serves the FairPlay server certificate (DER).
func IOSCertHandler(c *fiber.Ctx) error {
	s := getIOSFPSSession(c.Params("sid"))
	if s == nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "unknown or expired session"})
	}
	der, err := decodeBase64Flexible(s.CertB64)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	c.Set("Content-Type", "application/octet-stream")
	return c.Send(der)
}

func decodeBase64Flexible(s string) ([]byte, error) {
	clean := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if b, err := base64.StdEncoding.DecodeString(clean); err == nil {
		return b, nil
	}
	return base64.RawStdEncoding.DecodeString(strings.TrimRight(clean, "="))
}

// IOSKeyHandler proxies a FairPlay SPC from the browser to Jio's fpslive
// key-delivery endpoint and returns the CKC as raw bytes.
func IOSKeyHandler(c *fiber.Ctx) error {
	s := getIOSFPSSession(c.Params("sid"))
	if s == nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "unknown or expired session"})
	}
	if s.FPSKey == "" {
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"error": "no license url for channel"})
	}
	spc := c.Body()
	if len(spc) == 0 {
		return internalUtils.BadRequestError(c, "empty SPC body")
	}
	creds, err := utils.GetIOSCredentials()
	if err != nil || creds == nil || creds.AccessToken == "" {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "iOS session not logged in"})
	}
	sso := creds.SSOToken
	if sso == "" {
		sso = storeGetString("ssoToken")
	}
	deviceID := creds.DeviceID
	if deviceID == "" {
		deviceID = utils.GetDeviceID()
	}
	uniqueID := creds.UniqueID
	if uniqueID == "" {
		uniqueID = storeGetString("uniqueId")
	}
	crm := creds.CRM
	if crm == "" {
		crm = storeGetString("crm")
	}
	payload, _ := json.Marshal(map[string]string{"Spc": base64.StdEncoding.EncodeToString(spc)})
	req, err := http.NewRequest(http.MethodPost, s.FPSKey, bytes.NewReader(payload))
	if err != nil {
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"error": err.Error()})
	}
	for k, v := range iosAPIHeaders() {
		req.Header.Set(k, v)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("accessToken", creds.AccessToken)
	req.Header.Set("accesstoken", creds.AccessToken)
	req.Header.Set("ssotoken", sso)
	req.Header.Set("deviceId", deviceID)
	req.Header.Set("deviceid", deviceID)
	req.Header.Set("uniqueId", uniqueID)
	req.Header.Set("uniqueid", uniqueID)
	req.Header.Set("crmid", crm)
	req.Header.Set("subscriberId", crm)
	req.Header.Set("versionCode", "545")

	resp, err := newGatewayHTTPClient("").Do(req)
	if err != nil {
		utils.Log.Printf("IOS key request failed: %v", err)
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"error": err.Error()})
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"error": err.Error()})
	}
	if resp.StatusCode != http.StatusOK {
		utils.Log.Printf("IOS key upstream status %d: %s", resp.StatusCode, string(body))
		return c.Status(resp.StatusCode).JSON(fiber.Map{"error": "key delivery failed", "upstream": string(body)})
	}
	// Jio returns base64 text of the CKC (sometimes wrapped in JSON).
	ckc := body
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 && trimmed[0] == '{' {
		var m map[string]interface{}
		if err := json.Unmarshal(trimmed, &m); err == nil {
			for _, k := range []string{"Ck", "ck", "CKC", "ckc", "license", "License", "data"} {
				if v, ok := m[k].(string); ok && v != "" {
					if b, derr := decodeBase64Flexible(v); derr == nil {
						ckc = b
					}
					break
				}
			}
		}
	} else if b, derr := decodeBase64Flexible(string(trimmed)); derr == nil && len(b) > 0 {
		ckc = b
	}
	utils.Log.Printf("IOS key ok: SPC %d -> CKC %d", len(spc), len(ckc))
	c.Set("Content-Type", "application/octet-stream")
	return c.Send(ckc)
}

// IOSProxyHandler proxies FPSLive manifest/variant/segment requests through the
// configured gateway device (Jio network required by the CDN).
func IOSProxyHandler(c *fiber.Ctx) error {
	sid := c.Params("sid")
	s := getIOSFPSSession(sid)
	if s == nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "unknown or expired session"})
	}
	prefix := "/ios/" + sid + "/"
	fullPath := string(c.Request().URI().Path())
	rest := strings.TrimPrefix(fullPath, prefix)
	if rest == fullPath || rest == "" {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "bad proxy path"})
	}
	upstreamURL := iosCDNBaseURL + s.BasePath + rest
	req, err := http.NewRequest(http.MethodGet, upstreamURL, nil)
	if err != nil {
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"error": err.Error()})
	}
	creds, _ := utils.GetIOSCredentials()
	sso := ""
	if creds != nil {
		sso = creds.SSOToken
	}
	if sso == "" {
		sso = storeGetString("ssoToken")
	}
	crm := storeGetString("crm")
	uniqueID := storeGetString("uniqueId")
	deviceID := utils.GetDeviceID()
	iosToken := ""
	if creds != nil {
		iosToken = creds.AccessToken
		if creds.CRM != "" {
			crm = creds.CRM
		}
		if creds.UniqueID != "" {
			uniqueID = creds.UniqueID
		}
		if creds.DeviceID != "" {
			deviceID = creds.DeviceID
		}
	}
	req.Header.Set("Langid", "6")
	req.Header.Set("Subscriberid", crm)
	req.Header.Set("Uniqueid", uniqueID)
	req.Header.Set("Devicetype", "phone")
	req.Header.Set("Channelid", s.Channel)
	req.Header.Set("Appversion", "6.0.3")
	req.Header.Set("Ssotoken", sso)
	req.Header.Set("Accesstoken", iosToken)
	req.Header.Set("Os", "ios")
	req.Header.Set("Versioncode", "545")
	req.Header.Set("Usertype", "JIO")
	req.Header.Set("Deviceid", deviceID)
	req.Header.Set("Appname", "RJIL_JioTV")
	req.Header.Set("X-Platform", "iosmobile")
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", "en-IN,en;q=0.9")
	req.Header.Set("User-Agent", iosPlaybackUA)
	req.Header.Set("X-Playback-Session-Id", newIOSSessionID()+"-"+newIOSSessionID()+"-"+newIOSSessionID())
	req.Header.Set("Cookie", "__hdnea__="+s.HDNEA)
	if rng := c.Get("Range"); rng != "" {
		req.Header.Set("Range", rng)
	}
	device := strings.TrimSpace(config.Cfg.IOSGatewayDevice)
	client := newGatewayHTTPClient(device)
	resp, err := client.Do(req)
	if err != nil {
		utils.Log.Printf("IOS proxy fetch error %s: %v", rest, err)
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{
			"error":   "jio_network_required",
			"code":    "jio_network_required",
			"message": "Jio network gateway unavailable (" + device + "): reconnect the iPhone tether / Jio ODU, or switch to Widevine mode.",
			"detail":  err.Error(),
		})
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"error": err.Error()})
	}
	if resp.StatusCode == 450 {
		utils.Log.Printf("IOS proxy got 450 for %s (gateway=%q)", rest, device)
		return c.Status(450).JSON(fiber.Map{
			"error":   "jio_network_required",
			"message": "FPSLive CDN returned 450: a Jio network connection (iPhone tether / Jio ODU) is required for Apple HLS.",
		})
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		if strings.HasSuffix(rest, ".m3u8") {
			ct = "application/vnd.apple.mpegurl"
		} else if strings.HasSuffix(rest, ".ts") {
			ct = "video/mp2t"
		} else {
			ct = "application/octet-stream"
		}
	}
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		c.Set("Content-Range", cr)
	}
	utils.Log.Printf("IOS proxy GET %s -> %d (%d bytes)", lastPathPart(rest), resp.StatusCode, len(body))
	c.Set("Content-Type", ct)
	c.Status(resp.StatusCode)
	return c.Send(body)
}

func lastPathPart(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		p = p[i+1:]
	}
	if len(p) > 60 {
		return "..." + p[len(p)-57:]
	}
	return p
}

// IOSLiveHandler creates a session and redirects to the proxied manifest (for
// Apple-format M3U playlists).
func IOSLiveHandler(c *fiber.Ctx) error {
	channelID := c.Params("id")
	if err := EnsureFreshTokensIOS(); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error(), "code": "ios_login_required"})
	}
	fps, err := iosGetFPS(channelID)
	if err != nil {
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"error": err.Error()})
	}
	u, perr := url.Parse(fps.Result)
	if perr != nil {
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"error": perr.Error()})
	}
	basePath := u.Path
	if i := strings.LastIndex(basePath, "/"); i >= 0 {
		basePath = basePath[:i+1]
	}
	sid := storeIOSFPSSession(&iosFPSSession{
		Channel: channelID, HDNEA: parseHDNEAFromURL(fps.Result), FPSKey: fps.FPSKey,
		CertB64: fps.FPSToken, BasePath: basePath,
	})
	return c.Redirect("/ios/"+sid+"/index.m3u8", fiber.StatusFound)
}

// isSafariUserAgent reports whether the user agent looks like desktop Safari
// (and not Chrome/Chromium/Android/Firefox/Edge), which is where FairPlay EME
// is available.
func isSafariUserAgent(ua string) bool {
	l := strings.ToLower(ua)
	if !strings.Contains(l, "safari") {
		return false
	}
	for _, bad := range []string{"chrome", "chromium", "crios", "android", "firefox", "fxios", "edg/"} {
		if strings.Contains(l, bad) {
			return false
		}
	}
	return true
}
