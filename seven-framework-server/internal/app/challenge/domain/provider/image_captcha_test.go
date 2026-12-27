package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/challenge/domain"
	challengeinfra "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/challenge/infrastructure"
	randominfra "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/security/random"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/config"
)

func TestImageCaptchaPrepareGeneratesRefreshableImageAndSessionCode(t *testing.T) {
	provider := NewImageCaptchaChallengeStepProvider(challengeinfra.NewCaptchaService(randominfra.New(config.RandomConfig{CodeLength: 4})))
	session := &domain.ChallengeSession{}
	step := &domain.ChallengeStep{StepIdentifier: "step-captcha", ChallengeType: domain.ChallengeTypeImageCaptcha}

	if err := provider.Prepare(context.Background(), session, step); err != nil {
		t.Fatalf("prepare image captcha: %v", err)
	}
	code, _ := session.SessionContext[captchaContextKey(step)].(string)
	if len(code) != 4 {
		t.Fatalf("expected generated 4 character session code")
	}
	if step.UserInterfaceHints["imageType"] != "base64" {
		t.Fatalf("expected base64 image type hint, got %#v", step.UserInterfaceHints["imageType"])
	}
	if step.UserInterfaceHints["refreshable"] != true {
		t.Fatalf("expected refreshable hint, got %#v", step.UserInterfaceHints["refreshable"])
	}
	if image, _ := step.UserInterfaceHints["codeImage"].(string); image == "" {
		t.Fatalf("expected captcha image hint")
	}
	if _, ok := step.UserInterfaceHints["captchaCode"]; ok {
		t.Fatalf("captcha code must not be exposed as a separate UI hint: %#v", step.UserInterfaceHints)
	}
}

func TestImageCaptchaVerifyConsumesCodeOnce(t *testing.T) {
	provider := NewImageCaptchaChallengeStepProvider(challengeinfra.NewCaptchaService(randominfra.New(config.RandomConfig{CodeLength: 4})))
	session := &domain.ChallengeSession{}
	step := &domain.ChallengeStep{StepIdentifier: "step-captcha", ChallengeType: domain.ChallengeTypeImageCaptcha}

	if err := provider.Prepare(context.Background(), session, step); err != nil {
		t.Fatalf("prepare image captcha: %v", err)
	}
	code, _ := session.SessionContext[captchaContextKey(step)].(string)

	ok, err := provider.Verify(context.Background(), session, step, map[string]any{"captchaCode": " " + code + " "})
	if err != nil {
		t.Fatalf("verify image captcha: %v", err)
	}
	if !ok {
		t.Fatal("expected generated captcha code to verify")
	}
	if _, exists := session.SessionContext[captchaContextKey(step)]; exists {
		t.Fatalf("expected successful captcha verification to consume stored code")
	}

	ok, err = provider.Verify(context.Background(), session, step, map[string]any{"captchaCode": code})
	if err != nil {
		t.Fatalf("verify replayed image captcha: %v", err)
	}
	if ok {
		t.Fatal("expected consumed captcha code replay to fail")
	}
}

func TestImageCaptchaVerifyRejectsMissingExpectedCode(t *testing.T) {
	provider := NewImageCaptchaChallengeStepProvider(&challengeinfra.CaptchaService{})
	session := &domain.ChallengeSession{SessionContext: map[string]any{}}
	step := &domain.ChallengeStep{StepIdentifier: "step-captcha", ChallengeType: domain.ChallengeTypeImageCaptcha}

	ok, err := provider.Verify(context.Background(), session, step, map[string]any{"captchaCode": ""})
	if err != nil {
		t.Fatalf("verify image captcha: %v", err)
	}
	if ok {
		t.Fatal("expected missing captcha code in session context to fail verification")
	}
}

func TestImageCaptchaRefreshOverwritesSessionCodeAndKeepsPlainCodeOutOfHints(t *testing.T) {
	provider := NewImageCaptchaChallengeStepProvider(challengeinfra.NewCaptchaService(randominfra.New(config.RandomConfig{CodeLength: 4})))
	session := &domain.ChallengeSession{SessionContext: map[string]any{}}
	step := &domain.ChallengeStep{StepIdentifier: "step-captcha", ChallengeType: domain.ChallengeTypeImageCaptcha}
	oldCode := "sentinel-code-that-random-service-will-not-generate"
	session.SessionContext[captchaContextKey(step)] = oldCode

	if err := provider.Refresh(context.Background(), session, step); err != nil {
		t.Fatalf("refresh image captcha: %v", err)
	}
	newCode, _ := session.SessionContext[captchaContextKey(step)].(string)
	if len(newCode) != 4 || newCode == oldCode {
		t.Fatalf("expected refresh to overwrite session captcha code")
	}
	if _, ok := step.UserInterfaceHints["captchaCode"]; ok {
		t.Fatalf("captcha refresh must not expose captchaCode hint: %#v", step.UserInterfaceHints)
	}
	if _, ok := step.UserInterfaceHints["code"]; ok {
		t.Fatalf("captcha refresh must not expose plain code hint: %#v", step.UserInterfaceHints)
	}
	ok, err := provider.Verify(context.Background(), session, step, map[string]any{"captchaCode": oldCode})
	if err != nil {
		t.Fatalf("verify stale captcha code after refresh: %v", err)
	}
	if ok {
		t.Fatal("expected stale captcha code from before refresh to fail")
	}
	ok, err = provider.Verify(t.Context(), session, step, map[string]any{"captchaCode": newCode})
	if err != nil || ok {
		t.Fatal("incorrect submission must consume the image")
	}
}

func TestCaptchaExpiryAndBinding(t *testing.T) {
	p := NewImageCaptchaChallengeStepProvider(challengeinfra.NewCaptchaService(randominfra.New(config.RandomConfig{})))
	for _, which := range []string{"expiry", "action", "subject", "flow", "session", "mobile"} {
		session := &domain.ChallengeSession{SessionContext: map[string]any{"riskContext": map[string]any{"userAgent": "iPhone Mobile"}}}
		step := &domain.ChallengeStep{StepIdentifier: "image"}
		if err := p.Prepare(t.Context(), session, step); err != nil {
			t.Fatal(err)
		}
		code := valueString(session.SessionContext[captchaContextKey(step)])
		if len(code) != 5 || step.UserInterfaceHints["captchaNumeric"] != true {
			t.Fatal("mobile mode")
		}
		switch which {
		case "expiry":
			step.UserInterfaceHints["captchaExpiresAt"] = "2000-01-01T00:00:00Z"
		case "action":
			session.BusinessAction = "LOGIN"
		case "subject":
			session.SubjectIdentifier = "other"
		case "flow":
			session.FlowNonce = "other"
		case "session":
			session.ChallengeIdentifier = "other"
		}
		ok, err := p.Verify(t.Context(), session, step, map[string]any{"captchaCode": code})
		if err != nil || ok != (which == "mobile") {
			t.Fatal(which, err)
		}
	}
}

func TestAdaptivePuzzleAndAccessibleAlternative(t *testing.T) {
	p := NewImageCaptchaChallengeStepProvider(challengeinfra.NewCaptchaService(randominfra.New(config.RandomConfig{})))
	session := &domain.ChallengeSession{ChallengeIdentifier: "test"}
	step := &domain.ChallengeStep{StepIdentifier: "image"}
	key := captchaContextKey(step)
	issue := func() {
		t.Helper()
		if err := p.Refresh(t.Context(), session, step); err != nil {
			t.Fatal(err)
		}
	}
	verify := func(input string, want bool) {
		t.Helper()
		ok, err := p.Verify(t.Context(), session, step, map[string]any{"captchaCode": input})
		if err != nil || ok != want {
			t.Fatalf("verification got %t, want %t: %v", ok, want, err)
		}
	}
	issue()
	if step.UserInterfaceHints["puzzle"] != nil {
		t.Fatal("premature escalation")
	}
	issue()
	puzzle, ok := step.UserInterfaceHints["puzzle"].(map[string]any)
	if !ok || puzzle["x"] != nil || puzzle["solution"] != nil || puzzle["background"] == nil || puzzle["piece"] == nil {
		t.Fatal("bad public puzzle")
	}
	stale := "slide:" + valueString(session.SessionContext[key+".puzzle"])
	issue()
	verify(stale, false)
	issue()
	answer := "slide:" + valueString(session.SessionContext[key+".puzzle"])
	code := valueString(session.SessionContext[key])
	verify(answer, true)
	verify(answer, false)
	verify(code, false)
	issue()
	verify(valueString(session.SessionContext[key]), true)
	step.RequestCaptchaAudio = true
	issue()
	if step.UserInterfaceHints["puzzle"] != nil || step.UserInterfaceHints["captchaNumeric"] != true || !strings.HasPrefix(valueString(step.UserInterfaceHints["audio"]), "data:audio/wav;base64,UklGR") {
		t.Fatal("expected audio only with numeric challenge")
	}
	verify(valueString(session.SessionContext[key]), true)
	if step.UserInterfaceHints["audio"] != nil {
		t.Fatal("audio not consumed")
	}
	step.RequestCaptchaAudio = false
	step.AttemptNumber = 1
	session.SessionContext = nil
	issue()
	if step.UserInterfaceHints["puzzle"] == nil {
		t.Fatal("no escalation on failure")
	}
	verify("slide:"+valueString(puzzle["id"])+":-1", false)
}
