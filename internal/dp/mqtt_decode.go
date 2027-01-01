package dp

import (
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/dhumpf/x10-ctl/internal/pb"
)

// StationInfo holds dock state decoded from MQTT DP 173 (StationResponse).
type StationInfo struct {
	Valid           bool `json:"valid"`
	Connected       bool `json:"connected"`
	State           int  `json:"state"` // 0=idle, 1=washing, 2=drying, 3=removing_scale
	Busy            bool `json:"busy"`
	CleanLevel      int  `json:"clean_level"` // 0..4
	DirtyLevel      int  `json:"dirty_level"` // 0..4
	HasWaterPercent bool `json:"has_water_percent"`
	WaterPercent    int  `json:"water_percent"` // 0..100
	HasCleanLevel   bool `json:"has_clean_level"`
	HasDirtyLevel   bool `json:"has_dirty_level"`
}

// EffectiveWaterPercent returns the exact clean-water percentage if reported
// in field 5, or approximates from clean_level (field 3) if only that arrived.
func (s StationInfo) EffectiveWaterPercent() (int, bool) {
	if s.HasWaterPercent {
		return s.WaterPercent, true
	}
	if s.HasCleanLevel {
		switch s.CleanLevel {
		case 0:
			return 0, true
		case 1:
			return 15, true
		case 2:
			return 40, true
		case 3:
			return 65, true
		case 4:
			return 90, true
		}
	}
	return 0, false
}

// ErrorInfo holds active faults/warnings decoded from MQTT DP 177 (ErrorCode).
type ErrorInfo struct {
	Valid      bool     `json:"valid"`
	Errors     []uint32 `json:"errors,omitempty"`
	Warns      []uint32 `json:"warns,omitempty"`
	WaterEmpty bool     `json:"water_empty"`
	WasteFault bool     `json:"waste_fault"`
	NoDustBag  bool     `json:"no_dust_bag"`
	Summary    string   `json:"summary"`
}

// StreamChannels holds protocol 41 channel IDs learned from Metadata (channel 250).
type StreamChannels struct {
	MapData     int
	RoomOutline int
	RoomParams  int
}

func DefaultStreamChannels() StreamChannels {
	return StreamChannels{MapData: 2, RoomOutline: 4, RoomParams: 5}
}

// StreamRoom is one room decoded from protocol 41 RoomParams.
type StreamRoom struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Index int    `json:"index"`
}

var stdErrorNames = map[uint32]string{
	2310: "dustbin or filter not installed",
	3013: "robot water tank low",
	3020: "robot water tank removed",
	3110: "left mop not installed",
	3111: "right mop not installed",
	5014: "low battery shutdown",
	6010: "clean water tank not installed",
	6011: "clean water tank empty",
	6020: "wastewater tank not installed",
	6021: "wastewater tank full",
	6024: "wastewater tank not closed tightly",
	6025: "wastewater tank full or not seated",
	6030: "cleaning tray not installed",
	6031: "cleaning tray water full",
	6032: "cleaning tray not installed or water full",
	6111: "dust collection air leak",
	6112: "dust collection blocked",
	6113: "dust bag not installed",
	7035: "docking failed (station unpowered)",
	7055: "station not found (cannot mop)",
}

// ParseStation decodes DP 173 (proto.cloud.StationResponse).
func ParseStation(v any) (StationInfo, bool) {
	body, ok := rawDPBody(v)
	if !ok {
		return StationInfo{}, false
	}
	var st StationInfo
	st.Valid = true
	for _, f := range pb.ParseFields(body) {
		switch {
		case f.Num == 2 && f.Wire == 2:
			for _, sf := range pb.ParseFields(f.Data) {
				if sf.Wire != 0 {
					continue
				}
				switch sf.Num {
				case 1:
					st.Connected = sf.Val != 0
				case 2:
					st.State = int(sf.Val)
					if sf.Val != 0 {
						st.Busy = true
					}
				case 3, 4, 5, 6, 7:
					if sf.Val != 0 {
						st.Busy = true
					}
				}
			}
		case f.Num == 3 && f.Wire == 0:
			st.HasCleanLevel = true
			st.CleanLevel = int(f.Val)
		case f.Num == 4 && f.Wire == 0:
			st.HasDirtyLevel = true
			st.DirtyLevel = int(f.Val)
		case f.Num == 5 && f.Wire == 2:
			// Numerical { uint32 value = 1; }
			st.HasWaterPercent = true
			st.WaterPercent = 0
			for _, nf := range pb.ParseFields(f.Data) {
				if nf.Num == 1 && nf.Wire == 0 {
					st.WaterPercent = int(nf.Val)
				}
			}
		}
	}
	return st, true
}

func appendRepeatedUint32(dst []uint32, f pb.Field) []uint32 {
	if f.Wire == 0 {
		if f.Val != 0 {
			dst = append(dst, uint32(f.Val))
		}
		return dst
	}
	if f.Wire == 2 {
		i := 0
		for i < len(f.Data) {
			v, next, ok := pb.ReadVarint(f.Data, i)
			if !ok || next <= i {
				break
			}
			if v != 0 {
				dst = append(dst, uint32(v))
			}
			i = next
		}
	}
	return dst
}

func dedupeUint32(in []uint32) []uint32 {
	if len(in) == 0 {
		return nil
	}
	seen := map[uint32]bool{}
	out := make([]uint32, 0, len(in))
	for _, v := range in {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// ParseErrorWarning decodes DP 177 (proto.cloud.ErrorCode).
func ParseErrorWarning(v any) (ErrorInfo, bool) {
	body, ok := rawDPBody(v)
	if !ok {
		return ErrorInfo{}, false
	}
	var errs, warns []uint32
	for _, f := range pb.ParseFields(body) {
		switch f.Num {
		case 2:
			errs = appendRepeatedUint32(errs, f)
		case 3:
			warns = appendRepeatedUint32(warns, f)
		case 10:
			if f.Wire == 2 {
				for _, nf := range pb.ParseFields(f.Data) {
					switch nf.Num {
					case 1:
						errs = appendRepeatedUint32(errs, nf)
					case 2:
						warns = appendRepeatedUint32(warns, nf)
					}
				}
			}
		}
	}
	info := ErrorInfo{
		Valid:  true,
		Errors: dedupeUint32(errs),
		Warns:  dedupeUint32(warns),
	}
	all := dedupeUint32(append(append([]uint32{}, info.Errors...), info.Warns...))
	parts := make([]string, 0, len(all))
	for _, code := range all {
		switch code {
		case 6010, 6011, 3013, 3020:
			info.WaterEmpty = true
		case 6020, 6021, 6024, 6025, 6031, 6032:
			info.WasteFault = true
		case 6113, 2310:
			info.NoDustBag = true
		}
		if label, ok := stdErrorNames[code]; ok {
			parts = append(parts, fmt.Sprintf("E%d %s", code, label))
		} else {
			parts = append(parts, fmt.Sprintf("E%d", code))
		}
	}
	if len(parts) == 0 {
		info.Summary = "none"
	} else {
		info.Summary = strings.Join(parts, "; ")
	}
	return info, true
}

func unwrapDelimHex(hexStr string) ([]byte, bool) {
	if hexStr == "" {
		return nil, false
	}
	raw, err := hex.DecodeString(hexStr)
	if err != nil || len(raw) == 0 {
		return nil, false
	}
	n, off, ok := pb.ReadVarint(raw, 0)
	if !ok || n == 0 {
		return nil, false
	}
	if off+int(n) <= len(raw) {
		return raw[off : off+int(n)], true
	}
	return raw[off:], true
}

// ParseStreamMeta decodes protocol 41 channel 250 (stream.Metadata).
func ParseStreamMeta(hexStr string) (StreamChannels, bool) {
	body, ok := unwrapDelimHex(hexStr)
	if !ok {
		return DefaultStreamChannels(), false
	}
	ch := DefaultStreamChannels()
	found := false
	for _, f := range pb.ParseFields(body) {
		if f.Num == 2 && f.Wire == 2 {
			for _, cf := range pb.ParseFields(f.Data) {
				if cf.Wire != 0 {
					continue
				}
				switch cf.Num {
				case 3:
					ch.RoomOutline = int(cf.Val)
					found = true
				case 4:
					ch.RoomParams = int(cf.Val)
					found = true
				case 9:
					ch.MapData = int(cf.Val)
					found = true
				}
			}
		}
	}
	return ch, found
}

// ParseStreamRoomOutline extracts map_id from protocol 41 RoomOutline.
func ParseStreamRoomOutline(hexStr string) (int, bool) {
	body, ok := unwrapDelimHex(hexStr)
	if !ok {
		return 0, false
	}
	for _, f := range pb.ParseFields(body) {
		if f.Num == 1 && f.Wire == 0 && f.Val > 0 {
			return int(f.Val), true
		}
	}
	return 0, false
}

// ParseStreamMap extracts map id and name from protocol 41 Map.
func ParseStreamMap(hexStr string) (int, string, bool) {
	body, ok := unwrapDelimHex(hexStr)
	if !ok {
		return 0, "", false
	}
	var id int
	var name string
	for _, f := range pb.ParseFields(body) {
		switch {
		case f.Num == 8 && f.Wire == 0 && f.Val > 0:
			id = int(f.Val)
		case f.Num == 1 && f.Wire == 0 && id == 0 && f.Val > 0:
			id = int(f.Val)
		case f.Num == 7 && f.Wire == 2:
			name = string(f.Data)
		}
	}
	return id, name, id > 0 || name != ""
}

// ParseStreamRooms decodes protocol 41 RoomParams.
func ParseStreamRooms(hexStr string) ([]StreamRoom, bool) {
	body, ok := unwrapDelimHex(hexStr)
	if !ok {
		return nil, false
	}
	var rooms []StreamRoom
	for _, f := range pb.ParseFields(body) {
		if f.Num != 2 || f.Wire != 2 {
			continue
		}
		var r StreamRoom
		for _, rf := range pb.ParseFields(f.Data) {
			switch {
			case rf.Num == 1 && rf.Wire == 0:
				r.ID = int(rf.Val)
			case rf.Num == 2 && rf.Wire == 2:
				r.Name = string(rf.Data)
			case rf.Num == 6 && rf.Wire == 2:
				for _, of := range pb.ParseFields(rf.Data) {
					if of.Num == 1 && of.Wire == 0 {
						r.Index = int(of.Val)
					}
				}
			}
		}
		if r.ID > 0 {
			rooms = append(rooms, r)
		}
	}
	if len(rooms) == 0 {
		return nil, false
	}
	sort.Slice(rooms, func(i, j int) bool { return rooms[i].ID < rooms[j].ID })
	return rooms, true
}
