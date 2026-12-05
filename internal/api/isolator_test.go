package api

import "testing"

func TestValidateWorkloadRef(t *testing.T) {
	tests := []struct {
		name      string
		selectorA map[string]string
		selectorB map[string]string
		want      bool
	}{
		{
			name:      "selectors valid and different",
			selectorA: map[string]string{"app": "gateway"},
			selectorB: map[string]string{"app": "dashboard"},
			want:      true,
		},
		{
			name:      "selectors valid with different keys",
			selectorA: map[string]string{"app": "gateway", "tier": "edge"},
			selectorB: map[string]string{"app": "gateway"},
			want:      true,
		},
		{
			name:      "selectors equals",
			selectorA: map[string]string{"app": "gateway", "env": "prod"},
			selectorB: map[string]string{"app": "gateway", "env": "prod"},
			want:      false,
		},
		{
			name:      "selectorA empty",
			selectorA: map[string]string{},
			selectorB: map[string]string{"app": "dashboard"},
			want:      false,
		},
		{
			name:      "selectorB empty",
			selectorA: map[string]string{"app": "gateway"},
			selectorB: map[string]string{},
			want:      false,
		},
		{
			name:      "selectorA nil",
			selectorA: nil,
			selectorB: map[string]string{"app": "dashboard"},
			want:      false,
		},
		{
			name:      "selectorB nil",
			selectorA: map[string]string{"app": "gateway"},
			selectorB: nil,
			want:      false,
		},
		{
			name:      "both nil",
			selectorA: nil,
			selectorB: nil,
			want:      false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := validateWorkloadRef(tt.selectorA, tt.selectorB)
			if got != tt.want {
				t.Errorf("validateWorkloadRef(%v, %v) = %v; want %v", tt.selectorA, tt.selectorB, got, tt.want)
			}
		})
	}
}
