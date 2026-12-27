package infrastructure

import (
	"context"
	"fmt"
	"strings"

	randominfra "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/security/random"
)

type CaptchaService struct {
	random *randominfra.Service
}

func NewCaptchaService(random *randominfra.Service) *CaptchaService {
	return &CaptchaService{random: random}
}

const mixedAlphabet = "34679ACDEFGHJKMNPQRTUVWXY"

func (s *CaptchaService) Generate(ctx context.Context, enhanced, numeric bool) (string, string, error) {
	if s == nil || s.random == nil {
		return "", "", fmt.Errorf("captcha service is not configured")
	}
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	alphabet, length := mixedAlphabet, 4
	if numeric {
		alphabet, length = "0123456789", 5
	}
	answer, err := s.random.Characters(alphabet, length)
	if err != nil {
		return "", "", err
	}
	data, err := renderCaptcha(answer, enhanced)
	if err != nil {
		return "", "", err
	}
	return answer, data, nil
}

func (s *CaptchaService) Verify(expected, input string) bool {
	expected = strings.TrimSpace(expected)
	input = strings.TrimSpace(input)
	return expected != "" && input != "" && strings.EqualFold(expected, input)
}
