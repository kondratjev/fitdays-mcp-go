package fitdays

import "time"

// Measurement is one normalized weight/body-composition record.
type Measurement struct {
	SUID               int64              `json:"suid"`
	UID                int64              `json:"uid,omitempty"`
	MeasuredAt         time.Time          `json:"measured_at"`
	MeasuredAtUnix     int64              `json:"measured_at_unix,omitempty"`
	WeightKg           float64            `json:"weight_kg,omitempty"`
	WeightLb           float64            `json:"weight_lb,omitempty"`
	BMI                float64            `json:"bmi,omitempty"`
	BodyFatPct         float64            `json:"body_fat_pct,omitempty"`
	BodyFatKg          float64            `json:"body_fat_kg,omitempty"`
	SubcutaneousFatPct float64            `json:"subcutaneous_fat_pct,omitempty"`
	VisceralFat        float64            `json:"visceral_fat,omitempty"`
	MusclePct          float64            `json:"muscle_pct,omitempty"`
	MuscleMassKg       float64            `json:"muscle_mass_kg,omitempty"`
	SkeletalMusclePct  float64            `json:"skeletal_muscle_pct,omitempty"`
	SkeletalMuscleKg   float64            `json:"skeletal_muscle_kg,omitempty"`
	BoneMassKg         float64            `json:"bone_mass_kg,omitempty"`
	BodyWaterPct       float64            `json:"body_water_pct,omitempty"`
	BodyWaterKg        float64            `json:"body_water_kg,omitempty"`
	ProteinPct         float64            `json:"protein_pct,omitempty"`
	ProteinKg          float64            `json:"protein_kg,omitempty"`
	LeanBodyMassKg     float64            `json:"lean_body_mass_kg,omitempty"`
	BMR                float64            `json:"bmr,omitempty"`
	BodyAge            float64            `json:"body_age,omitempty"`
	BodyScore          float64            `json:"body_score,omitempty"`
	WHR                float64            `json:"whr,omitempty"`
	SMI                float64            `json:"smi,omitempty"`
	ObesityDegree      float64            `json:"obesity_degree,omitempty"`
	BodyType           int                `json:"body_type,omitempty"`
	Segmental          map[string]float64 `json:"segmental,omitempty"`
	HeartRate          float64            `json:"heart_rate,omitempty"`
	Impedance          float64            `json:"impedance,omitempty"`
	Electrodes         int                `json:"electrodes,omitempty"`
	HeightCm           float64            `json:"height_cm,omitempty"`
	DeviceID           string             `json:"device_id,omitempty"`
	DataID             string             `json:"data_id,omitempty"`
	Deleted            bool               `json:"deleted,omitempty"`
	IsWeightOnly       bool               `json:"is_weight_only,omitempty"`
	Ext                map[string]any     `json:"ext,omitempty"`
	Raw                map[string]any     `json:"-"`
}

// Metric returns a known, non-zero metric value.
func (m Measurement) Metric(name string) (float64, bool) {
	var v float64
	switch name {
	case "weight_kg":
		v = m.WeightKg
	case "weight_lb":
		v = m.WeightLb
	case "bmi":
		v = m.BMI
	case "body_fat_pct":
		v = m.BodyFatPct
	case "body_fat_kg":
		v = m.BodyFatKg
	case "subcutaneous_fat_pct":
		v = m.SubcutaneousFatPct
	case "visceral_fat":
		v = m.VisceralFat
	case "muscle_pct":
		v = m.MusclePct
	case "muscle_mass_kg":
		v = m.MuscleMassKg
	case "skeletal_muscle_pct":
		v = m.SkeletalMusclePct
	case "skeletal_muscle_kg":
		v = m.SkeletalMuscleKg
	case "bone_mass_kg":
		v = m.BoneMassKg
	case "body_water_pct":
		v = m.BodyWaterPct
	case "body_water_kg":
		v = m.BodyWaterKg
	case "protein_pct":
		v = m.ProteinPct
	case "protein_kg":
		v = m.ProteinKg
	case "lean_body_mass_kg":
		v = m.LeanBodyMassKg
	case "bmr":
		v = m.BMR
	case "body_age":
		v = m.BodyAge
	case "body_score":
		v = m.BodyScore
	case "whr":
		v = m.WHR
	case "smi":
		v = m.SMI
	case "obesity_degree":
		v = m.ObesityDegree
	case "heart_rate":
		v = m.HeartRate
	case "impedance":
		v = m.Impedance
	case "height_cm":
		v = m.HeightCm
	default:
		return 0, false
	}
	if v == 0 {
		return 0, false
	}
	return v, true
}

// Account is normalized account metadata.
type Account struct {
	UID              int64          `json:"uid,omitempty"`
	AccountID        string         `json:"account_id,omitempty"`
	Email            string         `json:"email,omitempty"`
	Phone            string         `json:"phone,omitempty"`
	ActiveSUID       int64          `json:"active_suid,omitempty"`
	WeightUnit       string         `json:"weight_unit,omitempty"`
	RulerUnit        string         `json:"ruler_unit,omitempty"`
	KitchenUnit      string         `json:"kitchen_unit,omitempty"`
	DailyWaterTarget float64        `json:"daily_water_target,omitempty"`
	CreatedAt        int64          `json:"created_at,omitempty"`
	UpdatedAt        int64          `json:"updated_at,omitempty"`
	Backend          string         `json:"backend,omitempty"`
	Raw              map[string]any `json:"-"`
}

// User is one family member inside an account.
type User struct {
	SUID           int64          `json:"suid"`
	UID            int64          `json:"uid,omitempty"`
	Nickname       string         `json:"nickname,omitempty"`
	Sex            int            `json:"sex,omitempty"`
	Birthday       string         `json:"birthday,omitempty"`
	HeightCm       float64        `json:"height_cm,omitempty"`
	TargetWeight   float64        `json:"target_weight,omitempty"`
	TargetWeightLb float64        `json:"target_weight_lb,omitempty"`
	PeopleType     int            `json:"people_type,omitempty"`
	Photo          string         `json:"photo,omitempty"`
	Deleted        bool           `json:"deleted,omitempty"`
	Raw            map[string]any `json:"-"`
}

// Device is a scale or other bound device.
type Device struct {
	DeviceID  string         `json:"device_id,omitempty"`
	Name      string         `json:"name,omitempty"`
	Remark    string         `json:"remark,omitempty"`
	MAC       string         `json:"mac,omitempty"`
	SN        string         `json:"sn,omitempty"`
	Model     string         `json:"model,omitempty"`
	Firmware  string         `json:"firmware,omitempty"`
	Hardware  string         `json:"hardware,omitempty"`
	Type      int            `json:"device_type,omitempty"`
	HeartRate bool           `json:"heart_rate,omitempty"`
	Offline   bool           `json:"offline,omitempty"`
	Raw       map[string]any `json:"-"`
}

// AuxRecord is one row from a non-weight collection.
type AuxRecord struct {
	Collection string         `json:"collection"`
	MeasuredAt time.Time      `json:"measured_at,omitempty"`
	SUID       int64          `json:"suid,omitempty"`
	Raw        map[string]any `json:"raw"`
}

// Snapshot is one normalized sync response.
type Snapshot struct {
	Account        Account                     `json:"account"`
	Users          []User                      `json:"users"`
	Devices        []Device                    `json:"devices"`
	Bindings       []map[string]any            `json:"-"`
	Measurements   []Measurement               `json:"measurements"`
	Collections    map[string][]map[string]any `json:"-"`
	DeletedWeights int                         `json:"deleted_weights,omitempty"`
	Raw            map[string]any              `json:"-"`
	FetchedAt      time.Time                   `json:"fetched_at,omitempty"`
	SyncDays       int                         `json:"sync_days,omitempty"`
}
