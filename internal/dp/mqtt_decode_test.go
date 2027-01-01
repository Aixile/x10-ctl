package dp

import (
	"testing"

	"github.com/dhumpf/x10-ctl/internal/pb"
)

func TestParseStation(t *testing.T) {
	// StationResponse: status{connected=true, state=DRYING(2)}, clean_level=HIGH(4), clean_water{value=85}
	status := append(pb.FieldVarint(1, 1), pb.FieldVarint(2, 2)...)
	water := pb.FieldVarint(1, 85)
	body := append(pb.FieldBytes(2, status), pb.FieldVarint(3, 4)...)
	body = append(body, pb.FieldBytes(5, water)...)

	st, ok := ParseStation(DPValue(body))
	if !ok {
		t.Fatal("ParseStation returned ok=false")
	}
	if !st.Connected || st.State != 2 || !st.Busy {
		t.Errorf("unexpected status: %+v", st)
	}
	pct, ok := st.EffectiveWaterPercent()
	if !ok || pct != 85 {
		t.Errorf("EffectiveWaterPercent = (%d, %v), want (85, true)", pct, ok)
	}
}

func TestParseErrorWarning(t *testing.T) {
	// Packed repeated uint32 in field 2: 6011 (water empty) + 6025 (waste full)
	packed := append(pb.Varint(6011), pb.Varint(6025)...)
	body := append(pb.FieldVarint(1, 123456), pb.FieldBytes(2, packed)...)
	info, ok := ParseErrorWarning(DPValue(body))
	if !ok {
		t.Fatal("ParseErrorWarning returned ok=false")
	}
	if !info.WaterEmpty || !info.WasteFault || info.NoDustBag {
		t.Errorf("unexpected flags: %+v", info)
	}
	if info.Summary == "none" {
		t.Errorf("expected non-empty summary, got %q", info.Summary)
	}

	// Empty error report clears flags
	clearBody := pb.FieldVarint(1, 999999)
	clearInfo, ok := ParseErrorWarning(DPValue(clearBody))
	if !ok || clearInfo.WaterEmpty || clearInfo.WasteFault || clearInfo.Summary != "none" {
		t.Errorf("expected cleared state, got %+v", clearInfo)
	}
}

func TestParseStreamRealCapturedHex(t *testing.T) {
	// Real channel 250 Metadata from T2351
	ch, ok := ParseStreamMeta("1C0A0208011216080110031804200528063007380840094802500A580B")
	if !ok || ch.MapData != 2 || ch.RoomOutline != 4 || ch.RoomParams != 5 {
		t.Errorf("ParseStreamMeta = (%+v, %v), want {2,4,5}", ch, ok)
	}

	// Real channel 4 RoomOutline prefix from T2351: length varint + field 1 (map_id=5)
	id, ok := ParseStreamRoomOutline("0408051001")
	if !ok || id != 5 {
		t.Errorf("ParseStreamRoomOutline = (%d, %v), want (5, true)", id, ok)
	}

	// Real RoomParams with Chinese room names 主卧 (id 1) and 客厅 (id 2)
	r1 := append(pb.FieldVarint(1, 1), pb.FieldBytes(2, []byte("主卧"))...)
	r2 := append(pb.FieldVarint(1, 2), pb.FieldBytes(2, []byte("客厅"))...)
	rp := append(pb.FieldBytes(2, r1), pb.FieldBytes(2, r2)...)
	delim := pb.Delim(rp)
	hexStr := ""
	const hexd = "0123456789ABCDEF"
	for _, b := range delim {
		hexStr += string([]byte{hexd[b>>4], hexd[b&0xf]})
	}
	rooms, ok := ParseStreamRooms(hexStr)
	if !ok || len(rooms) != 2 || rooms[0].Name != "主卧" || rooms[1].Name != "客厅" {
		t.Errorf("ParseStreamRooms = (%+v, %v)", rooms, ok)
	}
}
