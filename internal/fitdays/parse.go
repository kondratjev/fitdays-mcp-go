package fitdays

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// ParseLegacy normalizes a legacy syncFromServer payload.
func ParseLegacy(raw map[string]any) *Snapshot {
	s := &Snapshot{
		Users:        []User{},
		Devices:      []Device{},
		Bindings:     []map[string]any{},
		Measurements: []Measurement{},
		Collections:  emptyCollections(),
		Raw:          raw,
	}

	accountRaw := mapValue(raw["account"])
	if accountRaw == nil {
		accountRaw = map[string]any{}
	}
	s.Account = Account{
		UID:         int64(num(accountRaw["uid"])),
		Email:       String(accountRaw["email"]),
		Phone:       String(accountRaw["phone"]),
		ActiveSUID:  int64(num(accountRaw["active_suid"])),
		WeightUnit:  String(accountRaw["weight_unit"]),
		RulerUnit:   String(accountRaw["ruler_unit"]),
		KitchenUnit: String(accountRaw["kitchen_unit"]),
		CreatedAt:   int64(num(accountRaw["created_at"])),
		UpdatedAt:   int64(num(accountRaw["updated_at"])),
		Backend:     "legacy",
		Raw:         accountRaw,
	}

	for _, u := range mapsValue(raw["users"]) {
		s.Users = append(s.Users, User{
			SUID:           int64(num(u["suid"])),
			UID:            int64(num(u["uid"])),
			Nickname:       String(u["nickname"]),
			Sex:            int(num(u["sex"])),
			Birthday:       String(u["birthday"]),
			HeightCm:       num(u["height"]),
			TargetWeight:   num(u["target_weight"]),
			TargetWeightLb: num(u["target_weight_lb"]),
			PeopleType:     int(num(u["people_type"])),
			Photo:          String(u["photo"]),
			Deleted:        Bool(u["is_deleted"]),
			Raw:            u,
		})
	}
	if s.Account.ActiveSUID == 0 && len(s.Users) > 0 {
		s.Account.ActiveSUID = s.Users[0].SUID
	}

	for _, d := range mapsValue(raw["devices"]) {
		s.Devices = append(s.Devices, Device{
			DeviceID:  firstString(d["device_id"], d["id"]),
			Name:      String(d["name"]),
			Remark:    firstString(d["remark_name"], d["remark"]),
			MAC:       String(d["mac"]),
			SN:        String(d["sn"]),
			Model:     String(d["model"]),
			Firmware:  firstString(d["firmware_ver"], d["firmware"]),
			Hardware:  firstString(d["hardware_ver"], d["hardware"]),
			Type:      int(num(d["device_type"])),
			HeartRate: Bool(d["heart_rate"]) || Bool(d["hr"]),
			Offline:   Bool(d["offline"]),
			Raw:       d,
		})
	}
	s.Bindings = mapsValue(firstValue(raw, "bind_device", "bindings"))

	for key, keys := range map[string][]string{
		"height":     {"height_list", "heights"},
		"girth":      {"rulers_list", "rulers"},
		"balance":    {"balance_list", "balances"},
		"gravity":    {"gravity_list", "gravities"},
		"heart_rate": {"hr_list", "heart_rate_list", "hrs"},
		"impedance":  {"impedance_list", "impedances"},
		"jump_rope":  {"skip_list", "skips"},
		"products":   {"products", "product_list"},
	} {
		s.Collections[key] = mapsValue(firstValue(raw, keys...))
	}

	for _, w := range mapsValue(firstValue(raw, "weight_list", "weights")) {
		m := legacyMeasurement(w)
		if m.Deleted {
			s.DeletedWeights++
		}
		s.Measurements = append(s.Measurements, m)
	}
	return s
}

// ParsePlus normalizes a FitDays+ sync_from_server + sync_increments pair.
func ParsePlus(syncData, increments map[string]any) *Snapshot {
	s := &Snapshot{
		Users:        []User{},
		Devices:      []Device{},
		Bindings:     []map[string]any{},
		Measurements: []Measurement{},
		Collections:  emptyCollections(),
		Raw:          map[string]any{"sync": syncData, "increments": increments},
	}

	accountRaw := mapValue(syncData["account"])
	if accountRaw == nil {
		accountRaw = mapValue(increments["account"])
	}
	if accountRaw == nil {
		accountRaw = map[string]any{}
	}
	s.Account = Account{
		UID:         int64(num(accountRaw["uid"])),
		AccountID:   firstString(accountRaw["account_id"], accountRaw["accountId"]),
		Email:       String(accountRaw["email"]),
		Phone:       String(accountRaw["phone"]),
		ActiveSUID:  int64(num(accountRaw["active_suid"])),
		WeightUnit:  String(accountRaw["weight_unit"]),
		RulerUnit:   String(accountRaw["ruler_unit"]),
		KitchenUnit: String(accountRaw["kitchen_unit"]),
		CreatedAt:   int64(num(accountRaw["created_at"])),
		UpdatedAt:   int64(num(accountRaw["updated_at"])),
		Backend:     "plus",
		Raw:         accountRaw,
	}

	usersRaw := firstValue(increments, "users", "user_list")
	if usersRaw == nil {
		usersRaw = firstValue(syncData, "users", "user_list")
	}
	for _, u := range mapsValue(usersRaw) {
		suid := int64(num(u["suid"]))
		if suid == 0 {
			suid = int64(num(u["uid"]))
		}
		s.Users = append(s.Users, User{
			SUID:           suid,
			UID:            int64(num(u["account_id"])),
			Nickname:       String(u["nickname"]),
			Sex:            int(num(u["sex"])),
			Birthday:       String(u["birthday"]),
			HeightCm:       num(u["height"]),
			TargetWeight:   num(u["target_weight"]),
			TargetWeightLb: num(u["target_weight_lb"]),
			PeopleType:     int(num(u["people_type"])),
			Photo:          firstString(u["avatar"], u["photo"]),
			Deleted:        Bool(u["is_del"]) || Bool(u["is_deleted"]),
			Raw:            u,
		})
	}
	if s.Account.ActiveSUID == 0 && len(s.Users) > 0 {
		s.Account.ActiveSUID = s.Users[0].SUID
	}

	devicesRaw := firstValue(syncData, "devices", "device_list")
	for _, d := range mapsValue(devicesRaw) {
		s.Devices = append(s.Devices, Device{
			DeviceID:  firstString(d["device_id"], d["id"]),
			Name:      String(d["name"]),
			Remark:    String(d["remark"]),
			MAC:       String(d["mac"]),
			SN:        String(d["sn"]),
			Model:     String(d["model"]),
			Firmware:  firstString(d["firmware_ver"], d["firmware"]),
			Hardware:  firstString(d["hardware_ver"], d["hardware"]),
			Type:      int(num(d["device_type"])),
			HeartRate: Bool(d["heart_rate"]) || Bool(d["hr"]),
			Offline:   Bool(d["offline"]),
			Raw:       d,
		})
	}
	s.Bindings = mapsValue(firstValue(syncData, "bind_device", "bindings"))

	for key, keys := range map[string][]string{
		"height":     {"height_list", "heights"},
		"girth":      {"rulers_list", "rulers"},
		"balance":    {"balance_list", "balances"},
		"gravity":    {"gravity_list", "gravities"},
		"heart_rate": {"hr_list", "heart_rate_list", "hrs"},
		"impedance":  {"impedance_list", "impedances"},
		"jump_rope":  {"skip_list", "skips"},
		"products":   {"products", "product_list"},
	} {
		s.Collections[key] = mapsValue(firstValue(syncData, keys...))
	}

	deletedIDs := map[string]bool{}
	for _, v := range listValue(syncData["weight_delete_list"]) {
		id := ""
		if m := mapValue(v); m != nil {
			id = String(m["data_id"])
		} else {
			id = String(v)
		}
		if id != "" {
			deletedIDs[id] = true
		}
	}
	for _, w := range mapsValue(firstValue(syncData, "weights", "weight_list")) {
		m := plusMeasurement(w)
		if m.DataID != "" && deletedIDs[m.DataID] {
			m.Deleted = true
		}
		if m.Deleted {
			s.DeletedWeights++
		}
		s.Measurements = append(s.Measurements, m)
	}
	return s
}

func legacyMeasurement(w map[string]any) Measurement {
	m := Measurement{Raw: w}
	m.SUID = int64(num(w["suid"]))
	m.UID = int64(num(w["uid"]))
	if t, ok := ParseTime(w["measured_time"]); ok {
		m.MeasuredAt = t
		m.MeasuredAtUnix = t.Unix()
	}
	m.Deleted = Bool(w["is_deleted"])
	m.WeightKg = num(w["weight_g"]) / 1000
	if m.WeightKg == 0 {
		m.WeightKg = num(w["weight_kg"])
	}
	m.WeightLb = num(w["weight_lb"])
	m.BMI = num(w["bmi"])
	m.BodyFatPct = num(w["bfr"])
	m.SubcutaneousFatPct = num(w["sfr"])
	m.VisceralFat = num(w["uvi"])
	m.MusclePct = num(w["rom"])
	m.SkeletalMusclePct = num(w["rosm"])
	m.BoneMassKg = num(w["bm"])
	m.BodyWaterPct = num(w["vwc"])
	m.ProteinPct = num(w["pp"])
	m.BMR = num(w["bmr"])
	m.BodyAge = num(w["bodyage"])
	m.HeartRate = num(w["hr"])
	m.Impedance = num(w["adc"])
	m.Electrodes = int(num(w["electrode"]))
	m.HeightCm = num(w["height"])
	m.DeviceID = String(w["device_id"])
	m.DataID = firstString(w["data_id"], w["id"])
	m.Ext = extValue(w["ext_data"])
	if m.Ext == nil {
		m.Ext = extValue(w["ext"])
	}
	if m.HeightCm == 0 && m.Ext != nil {
		m.HeightCm = num(m.Ext["height"])
	}
	deriveMasses(&m)
	m.IsWeightOnly = m.BodyFatPct == 0 && m.Impedance == 0
	return m
}

func plusMeasurement(w map[string]any) Measurement {
	m := Measurement{Raw: w}
	m.SUID = int64(num(firstValue(w, "suid", "uid")))
	m.UID = int64(num(w["account_id"]))
	if t, ok := ParseTime(w["measure_time"]); ok {
		m.MeasuredAt = t
		m.MeasuredAtUnix = t.Unix()
	}
	m.Deleted = Bool(w["is_deleted"])
	m.WeightKg = num(w["weight_g"]) / 1000
	if m.WeightKg == 0 {
		m.WeightKg = num(w["weight_kg"])
	}
	m.WeightLb = num(w["weight_lb"])
	m.BMI = num(w["bmi"])
	m.BodyFatPct = num(w["pbf"])
	m.Impedance = parseImps(w["imps"])
	m.Electrodes = int(num(w["electrode"]))
	m.HeightCm = num(w["height"])
	m.DeviceID = String(w["device_id"])
	m.DataID = firstString(w["data_id"], w["id"])
	m.Ext = extValue(w["ext"])
	if m.Ext == nil {
		m.Ext = extValue(w["ext_data"])
	}
	if body := mapValue(m.Ext["body_composition"]); body != nil {
		m.SubcutaneousFatPct = num(body["subcutaneousFatPercent"])
		m.VisceralFat = num(body["visceralFat"])
		m.MusclePct = num(body["musclePercent"])
		m.SkeletalMusclePct = num(body["smPercent"])
		m.BoneMassKg = num(body["boneMass"])
		m.BodyWaterPct = num(body["moisturePercent"])
		m.ProteinPct = num(body["proteinPercent"])
		m.BMR = num(body["bmr"])
		m.BodyAge = num(body["physicalAge"])
		m.HeartRate = num(body["hr"])
	}
	if m.HeartRate == 0 {
		m.HeartRate = num(w["hr"])
	}
	deriveMasses(&m)
	if v, ok := w["is_weight_only"]; ok {
		m.IsWeightOnly = Bool(v)
	} else {
		m.IsWeightOnly = m.BodyFatPct == 0 && m.Impedance == 0
	}
	return m
}

func deriveMasses(m *Measurement) {
	if m.WeightKg <= 0 {
		return
	}
	if m.BodyFatPct > 0 && m.BodyFatKg == 0 {
		m.BodyFatKg = m.BodyFatPct * m.WeightKg / 100
	}
	if m.MusclePct > 0 && m.MuscleMassKg == 0 {
		m.MuscleMassKg = m.MusclePct * m.WeightKg / 100
	}
	if m.SkeletalMusclePct > 0 && m.SkeletalMuscleKg == 0 {
		m.SkeletalMuscleKg = m.SkeletalMusclePct * m.WeightKg / 100
	}
	if m.BodyWaterPct > 0 && m.BodyWaterKg == 0 {
		m.BodyWaterKg = m.BodyWaterPct * m.WeightKg / 100
	}
	if m.ProteinPct > 0 && m.ProteinKg == 0 {
		m.ProteinKg = m.ProteinPct * m.WeightKg / 100
	}
}

func emptyCollections() map[string][]map[string]any {
	return map[string][]map[string]any{
		"height":     {},
		"girth":      {},
		"balance":    {},
		"gravity":    {},
		"heart_rate": {},
		"impedance":  {},
		"jump_rope":  {},
		"products":   {},
	}
}

// Number accepts JSON numbers, numeric strings and integer variants.
func Number(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return finite(x)
	case float32:
		return finite(float64(x))
	case int:
		return float64(x), true
	case int8:
		return float64(x), true
	case int16:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint8:
		return float64(x), true
	case uint16:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
		return float64(x), true
	case json.Number:
		f, err := strconv.ParseFloat(x.String(), 64)
		if err != nil {
			return 0, false
		}
		return finite(f)
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 0, false
		}
		return finite(f)
	}
	return 0, false
}

func finite(v float64) (float64, bool) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

// String renders scalar wire values without scientific notation.
func String(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 32)
	case int:
		return strconv.Itoa(x)
	case int8:
		return strconv.FormatInt(int64(x), 10)
	case int16:
		return strconv.FormatInt(int64(x), 10)
	case int32:
		return strconv.FormatInt(int64(x), 10)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint:
		return strconv.FormatUint(uint64(x), 10)
	case uint8:
		return strconv.FormatUint(uint64(x), 10)
	case uint16:
		return strconv.FormatUint(uint64(x), 10)
	case uint32:
		return strconv.FormatUint(uint64(x), 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	}
	return ""
}

// Bool accepts JSON booleans, 0/1 numbers and common string spellings.
func Bool(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	if s, ok := v.(string); ok {
		switch strings.ToLower(strings.TrimSpace(s)) {
		case "1", "true", "yes", "y":
			return true
		default:
			return false
		}
	}
	if n, ok := Number(v); ok {
		return n != 0
	}
	return false
}

func num(v any) float64 {
	n, _ := Number(v)
	return n
}

func firstString(vals ...any) string {
	for _, v := range vals {
		if s := String(v); s != "" {
			return s
		}
	}
	return ""
}

func firstValue(m map[string]any, keys ...string) any {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			return v
		}
	}
	return nil
}

func mapValue(v any) map[string]any {
	switch x := v.(type) {
	case map[string]any:
		return x
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return nil
		}
		var m map[string]any
		if json.Unmarshal([]byte(s), &m) == nil {
			return m
		}
	}
	return nil
}

func extValue(v any) map[string]any {
	return mapValue(v)
}

func mapsValue(v any) []map[string]any {
	out := make([]map[string]any, 0)
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			if m := mapValue(e); m != nil {
				out = append(out, m)
			}
		}
	case []map[string]any:
		out = append(out, x...)
	case map[string]any:
		out = append(out, x)
	}
	return out
}

func listValue(v any) []any {
	switch x := v.(type) {
	case []any:
		return x
	case []string:
		out := make([]any, 0, len(x))
		for _, s := range x {
			out = append(out, s)
		}
		return out
	}
	if v == nil {
		return nil
	}
	return []any{v}
}

func parseImps(v any) float64 {
	if n, ok := Number(v); ok {
		return n
	}
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			if n, ok := Number(e); ok {
				return n
			}
		}
	case string:
		s := strings.Trim(x, "[] ")
		for _, part := range strings.FieldsFunc(s, func(r rune) bool {
			return r == ',' || r == ' ' || r == ';'
		}) {
			if n, ok := Number(part); ok {
				return n
			}
		}
	}
	return 0
}
