package contract

import (
	"errors"
	"testing"
)

func TestFaultExitCodesAndRedlineClassification(t *testing.T) {
	cases := []struct {
		name        string
		err         error
		wantExit    int
		wantCode    ErrorCode
		wantRedline bool
	}{
		{name: "nil_ok", err: nil, wantExit: ExitOK, wantCode: "", wantRedline: false},
		{
			name:        "config_invalid_usage_exit",
			err:         NewFault(ErrConfigInvalid, "bad flag"),
			wantExit:    ExitUsage,
			wantCode:    ErrConfigInvalid,
			wantRedline: false,
		},
		{
			name:        "stamina_redline",
			err:         NewFault(ErrSafetyRedlineBlocked, "top-right + blocked"),
			wantExit:    ExitRedline,
			wantCode:    ErrSafetyRedlineBlocked,
			wantRedline: true,
		},
		{
			name:        "wrapped_uipi_redline",
			err:         WrapFault(ErrUIPIPermissionDenied, "uipi elevation required", errors.New("access denied")),
			wantExit:    ExitRedline,
			wantCode:    ErrUIPIPermissionDenied,
			wantRedline: true,
		},
		{
			name:        "plain_runtime_error",
			err:         errors.New("socket closed"),
			wantExit:    ExitRuntime,
			wantCode:    ErrInternal,
			wantRedline: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExitCodeOf(tc.err); got != tc.wantExit {
				t.Fatalf("ExitCodeOf() = %d, want %d", got, tc.wantExit)
			}
			if got := CodeOf(tc.err); got != tc.wantCode {
				t.Fatalf("CodeOf() = %q, want %q", got, tc.wantCode)
			}
			if got := IsRedline(tc.err); got != tc.wantRedline {
				t.Fatalf("IsRedline() = %v, want %v", got, tc.wantRedline)
			}
		})
	}
}

func TestChannelAndLocaleNormalization(t *testing.T) {
	channelCases := []struct {
		raw  string
		want ChannelID
	}{
		{"", ChannelOfficialCN},
		{"official_cn", ChannelOfficialCN},
		{"bilibili", ChannelBilibiliCN},
		{"bilibili_cn", ChannelBilibiliCN},
		{"bili", ChannelBilibiliCN},
		{"global", ChannelGlobal},
		{"en_us", ChannelGlobal},
	}
	for _, tc := range channelCases {
		if got := ParseChannelID(tc.raw); got != tc.want {
			t.Errorf("ParseChannelID(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	if NormalizeLocale("en-US") != LocaleENUS {
		t.Fatalf("expected en-US -> en_us")
	}
	if NormalizeLocale("zh_cn") != LocaleZHCN {
		t.Fatalf("expected zh_cn -> zh_cn")
	}
	if !ControllerAdb.IsAdbLike() || !ControllerPlayCover.IsAdbLike() || ControllerWin32.IsAdbLike() {
		t.Fatalf("ControllerKind.IsAdbLike() mismatch")
	}
	if MaxSafeJSONInt != 9007199254740991 {
		t.Fatalf("MaxSafeJSONInt must equal 2^53 - 1, got %d", MaxSafeJSONInt)
	}
}

func TestRectGeometryOperations(t *testing.T) {
	rc := RectFromArray([4]int{100, 200, 80, 40})
	if c := rc.Center(); c.X != 140 || c.Y != 220 {
		t.Fatalf("Center() = %+v, want (140, 220)", c)
	}
	if !rc.Contains(100, 200) || rc.Contains(180, 240) {
		t.Fatalf("Contains half-open bounds check failed for %+v", rc)
	}
	if !rc.Intersects(Rect{X: 170, Y: 230, W: 20, H: 20}) || rc.Intersects(Rect{X: 180, Y: 240, W: 10, H: 10}) {
		t.Fatalf("Intersects check failed for %+v", rc)
	}
	if arr := rc.ToArray(); arr != [4]int{100, 200, 80, 40} {
		t.Fatalf("ToArray() = %v", arr)
	}
}
