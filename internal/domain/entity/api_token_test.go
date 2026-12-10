package entity

import (
	"strings"
	"testing"
	"time"
)

func TestGenerateApiToken(t *testing.T) {
	t.Run("正常系_目印つきでURLに安全な文字だけの平文を作る", func(t *testing.T) {
		token, err := GenerateApiToken()
		if err != nil {
			t.Fatalf("GenerateApiToken() error = %v", err)
		}

		if !strings.HasPrefix(token, ApiTokenPrefix) {
			t.Errorf("目印が付いていない: %q", token)
		}
		if !IsApiTokenFormat(token) {
			t.Errorf("自分で作った平文が形の検査を通らない: %q", token)
		}

		// 乱数32バイトの base64url(パディング無し)は43文字
		random := strings.TrimPrefix(token, ApiTokenPrefix)
		if len(random) != 43 {
			t.Errorf("乱数部分の長さ = %d, want 43", len(random))
		}
		if strings.ContainsAny(random, "+/=") {
			t.Errorf("URLに安全でない文字を含む: %q", random)
		}
	})

	t.Run("正常系_呼ぶたびに違う平文になる", func(t *testing.T) {
		a, err := GenerateApiToken()
		if err != nil {
			t.Fatalf("GenerateApiToken() error = %v", err)
		}
		b, err := GenerateApiToken()
		if err != nil {
			t.Fatalf("GenerateApiToken() error = %v", err)
		}

		if a == b {
			t.Errorf("同じ平文が2回作られた: %q", a)
		}
	})
}

func TestIsApiTokenFormat(t *testing.T) {
	random := strings.Repeat("A", 39) + "z9-_" // 43文字

	tests := []struct {
		name  string
		value string
		want  bool
	}{
		{"目印と43文字のbase64url", ApiTokenPrefix + random, true},

		{"空文字", "", false},
		{"目印だけ", ApiTokenPrefix, false},
		{"JWT", "eyJhbGciOiJIUzI1NiJ9.eyJ1aWQiOiJ4In0.sig", false},
		{"目印が途中にある", "x" + ApiTokenPrefix + random, false},
		{"目印の大文字小文字が違う", "VSR_PAT_" + random, false},
		{"1文字短い", ApiTokenPrefix + random[1:], false},
		{"1文字長い", ApiTokenPrefix + random + "A", false},
		{"base64urlに無い文字(+)", ApiTokenPrefix + strings.Repeat("A", 42) + "+", false},
		{"base64urlに無い文字(/)", ApiTokenPrefix + strings.Repeat("A", 42) + "/", false},
		{"パディングつき", ApiTokenPrefix + strings.Repeat("A", 42) + "=", false},
		{"末尾に空白", ApiTokenPrefix + strings.Repeat("A", 42) + " ", false},
		{"末尾に改行", ApiTokenPrefix + strings.Repeat("A", 42) + "\n", false},
		{"全角文字", ApiTokenPrefix + strings.Repeat("A", 40) + "あ", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsApiTokenFormat(tt.value); got != tt.want {
				t.Errorf("IsApiTokenFormat(%q) = %v, want %v", tt.value, got, tt.want)
			}
		})
	}
}

func TestHashApiToken(t *testing.T) {
	t.Run("正常系_SHA-256の16進64文字を返す", func(t *testing.T) {
		// printf 'vsr_pat_test' | sha256sum
		const want = "a9fc45f481889fd4cce54513bef4c64027ed63ed5449b2c08b96ce5e396ef124"

		if got := HashApiToken("vsr_pat_test"); got != want {
			t.Errorf("HashApiToken() = %q, want %q", got, want)
		}
	})

	t.Run("正常系_同じ平文は同じハッシュに違う平文は違うハッシュになる", func(t *testing.T) {
		if HashApiToken("vsr_pat_a") != HashApiToken("vsr_pat_a") {
			t.Error("同じ平文のハッシュが一致しない")
		}
		if HashApiToken("vsr_pat_a") == HashApiToken("vsr_pat_b") {
			t.Error("違う平文のハッシュが一致した")
		}
	})
}

func TestApiTokenHint(t *testing.T) {
	tests := []struct {
		name      string
		plaintext string
		want      string
	}{
		{"末尾4文字を返す", "vsr_pat_abcdefgh", "efgh"},
		{"短すぎる値は空文字", "abcd", ""},
		{"空文字", "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ApiTokenHint(tt.plaintext); got != tt.want {
				t.Errorf("ApiTokenHint() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestIsValidApiTokenLifetimeDays(t *testing.T) {
	tests := []struct {
		name string
		days int
		want bool
	}{
		{"30日", 30, true},
		{"90日", 90, true},
		{"1年", 365, true},
		{"既定の日数は選べる値に含まれる", ApiTokenDefaultLifetimeDays, true},

		{"未指定", 0, false},
		{"負の値", -1, false},
		{"選択肢に無い日数", 60, false},
		{"長すぎる日数", 3650, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsValidApiTokenLifetimeDays(tt.days); got != tt.want {
				t.Errorf("IsValidApiTokenLifetimeDays() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestApiTokenIsUsable(t *testing.T) {
	createdAt := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	expiresAt := createdAt.Add(90 * 24 * time.Hour)

	newToken := func() *ApiToken {
		return NewApiToken("01HD7Y3K8D6FDHMHTZ2GT41TN2", createdAt, "user-1", "Muse", "hash", "abcd", expiresAt)
	}

	t.Run("正常系_期限内で失効していなければ使える", func(t *testing.T) {
		if !newToken().IsUsable(expiresAt.Add(-time.Second)) {
			t.Error("期限の1秒前なのに使えない")
		}
	})

	t.Run("異常系_期限ちょうどは切れている", func(t *testing.T) {
		token := newToken()

		if !token.IsExpired(expiresAt) {
			t.Error("期限ちょうどなのに切れていない")
		}
		if token.IsUsable(expiresAt) {
			t.Error("期限ちょうどなのに使える")
		}
	})

	t.Run("異常系_失効させたものは期限内でも使えない", func(t *testing.T) {
		token := newToken()
		token.RevokedAt = createdAt.Add(time.Hour)

		if !token.IsRevoked() {
			t.Error("失効させたのに IsRevoked が false")
		}
		if token.IsUsable(createdAt.Add(2 * time.Hour)) {
			t.Error("失効させたのに使える")
		}
	})
}
