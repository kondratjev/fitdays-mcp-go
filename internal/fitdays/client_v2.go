package fitdays

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	v2AppVersion  = "2.0.3"
	v2App         = "Fitdays2"
	v2Package     = "cn.fitdays.fitdays"
	v2DefaultDays = 2200
)

// V2Base returns the regional FitDays 2.0 API base (no /api suffix).
func V2Base(region string) string {
	switch region {
	case "cn":
		return "https://cn-api.fitdays.com"
	case "us":
		return "https://us-api.fitdays.com"
	default:
		return "https://eu-api.fitdays.com"
	}
}

// loginV2 authenticates against the FitDays 2.0 backend. The app sends both the
// new double-MD5 digest and the legacy digest so migrated accounts can log in.
func (c *Client) loginV2(ctx context.Context) (Session, error) {
	clientID := c.v2ClientID()
	base := c.v2Base()
	creds := map[string]any{
		"identifier":     c.creds.Email,
		"passwordHash":   c.creds.V2PasswordHash,
		"passwordHashV1": c.creds.LegacyPasswordDigest,
	}
	body := map[string]any{"type": 1, "credentials": creds}
	code, msg, data, err := c.v2Post(ctx, base, "/api/app/account/login", body, "", clientID)
	if err != nil {
		return Session{}, err
	}
	if !v2Success(code) {
		return Session{}, &APIError{Backend: "v2", Code: code, Message: msg}
	}
	access := mapValue(data["accessInfo"])
	if access == nil {
		access = mapValue(data["access"])
	}
	if access == nil {
		access = data
	}
	token := firstString(access["accessToken"], access["access_token"], access["token"],
		data["accessToken"], data["token"])
	if token == "" {
		return Session{}, &APIError{Backend: "v2", Code: code, Message: "login response missing access token"}
	}
	account := mapValue(data["accountInfo"])
	if account == nil {
		account = mapValue(data["account"])
	}
	if account == nil {
		account = map[string]any{}
	}
	sess := c.Session()
	sess.Backend = "v2"
	sess.Token = token
	sess.RefreshToken = firstString(access["refreshToken"], access["refresh_token"],
		data["refreshToken"], data["refresh_token"])
	sess.AccountID = firstString(account["accountId"], account["account_id"],
		data["accountId"], data["account_id"])
	sess.UID = firstInt(account["accountId"], account["uid"], data["accountId"], data["uid"])
	sess.ActiveSUID = firstInt(account["activeAccountUserId"], account["activeAccountId"],
		account["activeSuid"], data["activeAccountUserId"], data["activeSuid"])
	sess.ClientID = clientID
	sess.APIBase = base
	c.store(sess)
	return sess, nil
}

// syncV2 fetches account, profiles, devices, weights and auxiliary collections
// from the FitDays 2.0 per-module API.
func (c *Client) syncV2(ctx context.Context, days int) (*Snapshot, Session, error) {
	if days <= 0 {
		days = v2DefaultDays
	}
	sess := c.Session()
	base := c.v2Base()
	clientID := c.v2ClientID()
	snap := &Snapshot{
		Collections: emptyCollections(),
		Raw:         map[string]any{},
		FetchedAt:   time.Now().UTC(),
		SyncDays:    days,
	}
	account, err := c.v2Call(ctx, base, "/api/app/account/getInfo", map[string]any{}, sess.Token, clientID)
	if err != nil {
		return nil, sess, err
	}
	snap.Raw["account"] = account
	snap.Account = parseV2Account(account)
	if snap.Account.ActiveSUID == 0 {
		snap.Account.ActiveSUID = sess.ActiveSUID
	}

	users, err := c.v2Call(ctx, base, "/api/app/account/user/getList", map[string]any{}, sess.Token, clientID)
	if err != nil {
		snap.Raw["users_error"] = err.Error()
	} else {
		snap.Raw["users"] = users
		snap.Users = parseV2Users(v2List(users))
	}
	if snap.Account.ActiveSUID == 0 && len(snap.Users) > 0 {
		snap.Account.ActiveSUID = snap.Users[0].SUID
	}

	devices, err := c.v2Call(ctx, base, "/api/app/device/getList", map[string]any{}, sess.Token, clientID)
	if err != nil {
		snap.Raw["devices_error"] = err.Error()
	} else {
		snap.Raw["devices"] = devices
		snap.Devices = parseV2Devices(v2List(devices))
	}

	weightRows, weightRaw, err := c.v2WeightRows(ctx, base, sess.Token, clientID, map[string]any{})
	if err != nil {
		return nil, sess, err
	}
	if details, derr := c.v2WeightDetails(ctx, base, sess.Token, clientID, weightRows); derr != nil {
		snap.Raw["weights_detail_error"] = derr.Error()
	} else {
		weightRows = details
	}
	snap.Raw["weights"] = weightRaw
	for _, row := range weightRows {
		m := parseV2Measurement(row)
		if m.MeasuredAt.IsZero() {
			continue
		}
		if m.Deleted {
			snap.DeletedWeights++
		}
		snap.Measurements = append(snap.Measurements, m)
	}

	for _, kind := range []struct {
		name string
		path string
	}{
		{"height", "/api/app/module/height/measureRecord/getList"},
		{"girth", "/api/app/module/bodyCirc/measureRecord/getList"},
		{"heart_rate", "/api/app/module/heartRate/measureRecord/getList"},
		{"drink_water", "/api/app/module/drinkWater/measureRecord/getList"},
		{"nutrition", "/api/app/module/nutrition/intakeRecord/getList"},
	} {
		rows, _, err := c.v2PagedList(ctx, base, sess.Token, clientID, kind.path, map[string]any{})
		if err != nil {
			snap.Raw[kind.name+"_error"] = err.Error()
			continue
		}
		snap.Raw[kind.name] = rows
		snap.Collections[kind.name] = rows
	}

	current := c.Session()
	current.Backend = "v2"
	current.APIBase = base
	current.ClientID = clientID
	if current.Token == "" {
		current.Token = sess.Token
	}
	c.store(current)
	return snap, current, nil
}

// v2PagedList pages through a 2.0 module list. An empty where mirrors the
// app's initial pull and avoids server-side timestamp unit assumptions.
func (c *Client) v2PagedList(ctx context.Context, base, token, clientID, path string, where map[string]any) ([]map[string]any, map[string]any, error) {
	const size = 500
	orderBy := map[string]any{"dataAt": "desc"}
	var rows []map[string]any
	var first map[string]any
	for page := 1; page <= 100; page++ {
		body := map[string]any{
			"where":   where,
			"orderBy": orderBy,
			"page":    map[string]any{"current": page, "size": size},
		}
		data, err := c.v2Call(ctx, base, path, body, token, clientID)
		if err != nil {
			return nil, nil, err
		}
		if page == 1 {
			first = data
		}
		pageRows := v2List(data)
		rows = append(rows, pageRows...)
		pages := int(num(firstValue(mapValue(data["page"]), "pages", "totalPages", "pageCount")))
		if pages > page {
			continue
		}
		if pages == 0 && len(pageRows) == size {
			continue
		}
		break
	}
	if first == nil {
		first = map[string]any{}
	}
	first["list"] = rows
	return rows, first, nil
}

func (c *Client) v2WeightRows(ctx context.Context, base, token, clientID string, where map[string]any) ([]map[string]any, map[string]any, error) {
	return c.v2PagedList(ctx, base, token, clientID, "/api/app/module/weight/measureRecord/getList", where)
}

// v2WeightDetails fetches full records (body composition, segments, heart rate)
// for the list rows. The app's detail pass selects by where.recordIds.
func (c *Client) v2WeightDetails(ctx context.Context, base, token, clientID string, rows []map[string]any) ([]map[string]any, error) {
	ids := make([]string, 0, len(rows))
	seen := map[string]bool{}
	for _, row := range rows {
		id := firstString(row["recordId"], row["dataId"], row["id"])
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return rows, nil
	}
	data, err := c.v2Call(ctx, base, "/api/app/module/weight/measureRecord/getList", map[string]any{
		"where":   map[string]any{"recordIds": ids},
		"orderBy": map[string]any{"dataAt": "desc"},
		"page":    map[string]any{"current": 1, "size": 10000},
	}, token, clientID)
	if err != nil {
		return nil, err
	}
	detail := map[string]map[string]any{}
	for _, row := range v2List(data) {
		id := firstString(row["recordId"], row["dataId"], row["id"])
		if id != "" {
			detail[id] = row
		}
	}
	if len(detail) == 0 {
		return rows, nil
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if full, ok := detail[firstString(row["recordId"], row["dataId"], row["id"])]; ok {
			out = append(out, full)
		} else {
			out = append(out, row)
		}
	}
	return out, nil
}

func (c *Client) v2Call(ctx context.Context, base, path string, body any, token, clientID string) (map[string]any, error) {
	code, msg, data, err := c.v2Post(ctx, base, path, body, token, clientID)
	if err != nil {
		return nil, err
	}
	if !v2Success(code) {
		return nil, &APIError{Backend: "v2", Code: code, Message: msg}
	}
	return data, nil
}

func (c *Client) v2Post(ctx context.Context, base, path string, body any, token, clientID string) (int, string, map[string]any, error) {
	country, language := legacyLocale(c.creds.Region)
	headers := map[string]string{
		"X-Wl-App":          v2App,
		"X-Wl-App-Ver":      v2AppVersion,
		"X-Wl-App-Package":  v2Package,
		"X-Wl-Device-Os":    "android",
		"X-Wl-Device-Model": legacyDeviceModel,
		"X-Wl-Country":      country,
		"X-Wl-Language":     language,
		"X-Wl-Timezone":     "UTC",
		"X-Wl-Client-Id":    clientID,
		"User-Agent":        "Fitdays/" + v2AppVersion,
	}
	if token != "" {
		headers["X-Access-Token"] = token
	}
	endpoint := strings.TrimRight(base, "/") + "/" + strings.TrimLeft(path, "/")
	status, raw, err := c.httpc.PostJSON(ctx, endpoint, body, headers)
	if err != nil {
		return 0, "", nil, sanitizeTransportError(err)
	}
	code, msg, data, decodeErr := decodeEnvelope(raw)
	if decodeErr != nil {
		if status >= 400 {
			return 0, "", nil, fmt.Errorf("v2 HTTP %d", status)
		}
		return 0, "", nil, fmt.Errorf("v2 response: %w", decodeErr)
	}
	return code, msg, data, nil
}

func (c *Client) v2Base() string {
	if c.creds.V2APIBase != "" {
		return strings.TrimRight(c.creds.V2APIBase, "/")
	}
	sess := c.Session()
	if sess.APIBase != "" && sess.Backend == "v2" {
		return strings.TrimRight(sess.APIBase, "/")
	}
	return V2Base(c.creds.Region)
}

func (c *Client) v2ClientID() string {
	sess := c.Session()
	if sess.ClientID != "" {
		return sess.ClientID
	}
	return NewRequestID()
}

func v2Success(code int) bool { return code == 0 || code == 200 }

func (c *Client) plusFallback(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Backend != "plus" {
		return false
	}
	switch apiErr.Code {
	case 11000, 11008, 11010, 11022:
		return true
	}
	lower := strings.ToLower(apiErr.Message)
	return strings.Contains(lower, "not exist") || strings.Contains(lower, "migrat") ||
		strings.Contains(lower, "freeze")
}

func v2List(data map[string]any) []map[string]any {
	if data == nil {
		return nil
	}
	for _, key := range []string{"list", "records", "items", "data"} {
		if v, ok := data[key]; ok {
			return mapsValue(v)
		}
	}
	if data["page"] != nil {
		return nil
	}
	if rows := mapsValue(data); len(rows) > 0 && len(data) <= 3 {
		return rows
	}
	return nil
}

func parseV2Account(data map[string]any) Account {
	if data == nil {
		return Account{Backend: "v2"}
	}
	a := Account{
		AccountID:        firstString(data["accountId"], data["account_id"], data["id"]),
		Email:            firstString(data["email"], data["identifier"]),
		Phone:            firstString(data["phone"], data["mobile"]),
		ActiveSUID:       firstInt(data["activeAccountUserId"], data["activeAccountId"], data["activeSuid"]),
		WeightUnit:       firstString(data["weightUnit"], data["weight_unit"]),
		RulerUnit:        firstString(data["rulerUnit"], data["ruler_unit"]),
		KitchenUnit:      firstString(data["kitchenUnit"], data["kitchen_unit"]),
		DailyWaterTarget: v2WaterTarget(data),
		CreatedAt:        int64(num(firstValue(data, "createdAt", "created_at"))),
		UpdatedAt:        int64(num(firstValue(data, "updatedAt", "updated_at"))),
		Backend:          "v2",
		Raw:              data,
	}
	a.UID = int64(num(firstValue(data, "accountId", "uid")))
	return a
}

func parseV2Users(rows []map[string]any) []User {
	out := make([]User, 0, len(rows))
	for _, r := range rows {
		u := User{
			SUID:           firstInt(r["accountUserId"], r["account_user_id"], r["suid"], r["id"]),
			UID:            firstInt(r["accountId"], r["uid"]),
			Nickname:       firstString(r["nickname"], r["name"], r["userName"]),
			Sex:            int(num(firstValue(r, "sex", "gender"))),
			Birthday:       firstString(r["birthday"], r["birthDate"]),
			HeightCm:       num(firstValue(r, "height", "heightCm", "height_cm")),
			TargetWeight:   num(firstValue(r, "targetWeight", "target_weight", "targetWeightKg")),
			TargetWeightLb: num(firstValue(r, "targetWeightLb", "target_weight_lb")),
			PeopleType:     int(num(firstValue(r, "peopleType", "people_type"))),
			Photo:          firstString(r["photo"], r["avatar"], r["avatarUrl"]),
			Deleted:        Bool(firstValue(r, "deleted", "isDeleted", "is_deleted")),
			Raw:            r,
		}
		out = append(out, u)
	}
	return out
}

func parseV2Devices(rows []map[string]any) []Device {
	out := make([]Device, 0, len(rows))
	for _, r := range rows {
		d := Device{
			DeviceID: firstString(r["iotDeviceId"], r["deviceId"], r["device_id"], r["id"]),
			Name:     firstString(r["name"], r["deviceName"], r["productName"]),
			Remark:   firstString(r["remarkName"], r["remark"]),
			MAC:      firstString(r["mac"], r["macAddress"]),
			SN:       firstString(r["sn"], r["serialNumber"]),
			Model:    firstString(r["model"], r["modelName"]),
			Firmware: firstString(r["firmwareVersion"], r["firmware_ver"]),
			Hardware: firstString(r["hardwareVersion"], r["hardware_ver"]),
			Type:     int(num(firstValue(r, "deviceType", "type"))),
			Raw:      r,
		}
		out = append(out, d)
	}
	return out
}

func parseV2Measurement(row map[string]any) Measurement {
	measuredAt, _ := ParseTime(firstValue(row, "measureTime", "measure_time", "measuredTime", "dataAt", "data_at", "createdAt", "time"))
	m := Measurement{
		SUID:       firstInt(row["accountUserId"], row["account_user_id"], row["suid"], row["userId"]),
		MeasuredAt: measuredAt,
		DeviceID:   firstString(row["iotDeviceId"], row["deviceId"], row["device_id"]),
		DataID:     firstString(row["recordId"], row["dataId"], row["id"]),
		Deleted:    Bool(firstValue(row, "deleted", "isDeleted", "is_deleted")),
		Raw:        row,
	}
	m.MeasuredAtUnix = m.MeasuredAt.Unix()
	comp := mapValue(row["bodyComposition"])
	if comp == nil {
		comp = mapValue(row["bodyCompositionInfo"])
	}
	if comp == nil {
		comp = mapValue(row["body_composition"])
	}
	get := func(keys ...string) float64 {
		if v, ok := Number(firstValue(row, keys...)); ok {
			return v
		}
		if comp != nil {
			return num(firstValue(comp, keys...))
		}
		return 0
	}
	m.WeightKg = get("weight", "weightKg", "weight_kg")
	if m.WeightKg == 0 {
		if g := get("weightG", "weight_g"); g != 0 {
			m.WeightKg = g / 1000
		}
	}
	m.WeightLb = get("weightLb", "weight_lb")
	m.BMI = get("bmi", "BMI")
	m.BodyFatPct = get("bodyFat", "bodyFatPercent", "bodyFatPct", "pbf")
	m.BodyFatKg = get("fatMass", "bodyFatMass", "bodyFatKg")
	m.SubcutaneousFatPct = get("subcutaneousFat", "subcutaneousFatPercent", "subcutaneousFatPct")
	m.VisceralFat = get("visceralFat", "visceralFatLevel")
	m.MusclePct = get("muscle", "musclePercent", "musclePct")
	m.MuscleMassKg = get("muscleMass", "muscleMassKg", "muscleKg")
	m.SkeletalMusclePct = get("skeletalMuscle", "skeletalMusclePercent", "smmPercent", "smPercent")
	m.SkeletalMuscleKg = get("skeletalMuscleMass", "smm", "smmKg")
	m.BoneMassKg = get("boneMass", "boneMassKg", "bone")
	m.BodyWaterPct = get("water", "bodyWaterPercent", "waterPercent", "moisturePercent", "vwc")
	m.BodyWaterKg = get("waterMass", "bodyWaterMass", "waterKg")
	m.ProteinPct = get("protein", "proteinPercent", "proteinPct")
	m.ProteinKg = get("proteinMass", "proteinKg")
	m.LeanBodyMassKg = get("lbm", "leanBodyMass", "leanBodyMassKg")
	m.BMR = get("bmr", "BMR")
	m.BodyAge = get("physicalAge", "bodyAge", "bodyage")
	m.BodyScore = get("bodyScore")
	m.WHR = get("whr", "WHR")
	m.SMI = get("smi", "SMI")
	m.ObesityDegree = get("obesityDegree", "obesity")
	m.BodyType = int(get("bodyType"))
	m.HeartRate = get("heartRate", "hr")
	if m.HeartRate == 0 {
		m.HeartRate = num(firstValue(mapValue(row["hrInfo"]), "heartRate", "hr"))
	}
	m.Impedance = get("impedance", "imps", "adc")
	m.Electrodes = int(get("electrodes", "electrode"))
	m.HeightCm = get("height", "heightCm")
	m.Segmental = v2Segmental(row)
	m.IsWeightOnly = Bool(firstValue(row, "isWeightOnly", "is_weight_only"))
	if m.IsWeightOnly || (m.BodyFatPct == 0 && m.Impedance == 0) {
		m.IsWeightOnly = true
	}
	deriveV2Masses(&m)
	return m
}

func deriveV2Masses(m *Measurement) {
	if m.WeightKg <= 0 {
		return
	}
	if m.BodyFatKg == 0 && m.BodyFatPct != 0 {
		m.BodyFatKg = round2(m.WeightKg * m.BodyFatPct / 100)
	}
	if m.MuscleMassKg == 0 && m.MusclePct != 0 {
		m.MuscleMassKg = round2(m.WeightKg * m.MusclePct / 100)
	}
	if m.BodyWaterKg == 0 && m.BodyWaterPct != 0 {
		m.BodyWaterKg = round2(m.WeightKg * m.BodyWaterPct / 100)
	}
	if m.ProteinKg == 0 && m.ProteinPct != 0 {
		m.ProteinKg = round2(m.WeightKg * m.ProteinPct / 100)
	}
}

func round2(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}

// v2Segmental maps the 2.0 segmental body-composition object to flat keys such
// as left_arm_fat_kg.
func v2Segmental(row map[string]any) map[string]float64 {
	candidates := []map[string]any{row}
	for _, key := range []string{"bodyComposition", "bodyCompositionInfo", "body_composition"} {
		if comp := mapValue(row[key]); comp != nil {
			candidates = append(candidates, comp)
		}
	}
	var segment map[string]any
	for _, parent := range candidates {
		for _, key := range []string{"segment", "segments", "segmentInfo", "bodySegment", "bodySegments"} {
			if segment = mapValue(parent[key]); segment != nil {
				break
			}
		}
		if segment != nil {
			break
		}
	}
	if segment == nil {
		return nil
	}
	out := map[string]float64{}
	for key, value := range segment {
		if v, ok := Number(value); ok && v != 0 {
			out[snakeCase(key)] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func snakeCase(s string) string {
	var b strings.Builder
	for i, r := range s {
		if r >= 'A' && r <= 'Z' {
			if i > 0 && s[i-1] != '_' && !(s[i-1] >= 'A' && s[i-1] <= 'Z') {
				b.WriteByte('_')
			}
			b.WriteRune(r + ('a' - 'A'))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func v2WaterTarget(data map[string]any) float64 {
	if v := num(firstValue(data, "dailyWaterTarget", "waterTarget", "dailyWaterIntake")); v != 0 {
		return v
	}
	for _, key := range []string{"config", "accountConfig", "settings"} {
		if nested := mapValue(data[key]); nested != nil {
			if v := num(firstValue(nested, "dailyWaterTarget", "waterTarget", "dailyWaterIntake")); v != 0 {
				return v
			}
		}
	}
	return 0
}

// WeightAnalysis returns the server AI analysis for one weight record.
func (c *Client) WeightAnalysis(ctx context.Context, recordID string) (map[string]any, error) {
	if recordID == "" {
		return nil, fmt.Errorf("record id is required")
	}
	var data map[string]any
	var err error
	for attempt := 0; attempt < 2; attempt++ {
		sess := c.Session()
		data, err = c.v2Call(ctx, c.v2Base(), "/api/app/module/weight/measureRecord/analysis",
			map[string]any{"recordId": recordID}, sess.Token, c.v2ClientID())
		if err == nil {
			return data, nil
		}
		var apiErr *APIError
		if attempt > 0 || !errors.As(err, &apiErr) || apiErr.Code != 10000 {
			return nil, err
		}
		if _, loginErr := c.Login(ctx); loginErr != nil {
			return nil, loginErr
		}
	}
	return nil, err
}
