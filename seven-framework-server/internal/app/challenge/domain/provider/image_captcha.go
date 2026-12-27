package provider

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/challenge/domain"
	challengeinfra "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/challenge/infrastructure"
	apperrors "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/common/errors"
)

type ImageCaptchaChallengeStepProvider struct {
	captcha *challengeinfra.CaptchaService
}

func NewImageCaptchaChallengeStepProvider(captcha *challengeinfra.CaptchaService) *ImageCaptchaChallengeStepProvider {
	return &ImageCaptchaChallengeStepProvider{captcha: captcha}
}

func (p *ImageCaptchaChallengeStepProvider) Type() domain.ChallengeType {
	return domain.ChallengeTypeImageCaptcha
}

func (p *ImageCaptchaChallengeStepProvider) Prepare(ctx context.Context, session *domain.ChallengeSession, step *domain.ChallengeStep) error {
	return p.issue(ctx, session, step, false)
}

func (p *ImageCaptchaChallengeStepProvider) Refresh(ctx context.Context, session *domain.ChallengeSession, step *domain.ChallengeStep) error {
	return p.issue(ctx, session, step, true)
}

var captchaEvents, _ = otel.Meter("seven.challenge").Int64Counter("seven.captcha.events")

func countCaptcha(ctx context.Context, outcome string) {
	captchaEvents.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", outcome)))
}

func captchaBinding(session *domain.ChallengeSession) string {
	return strings.Join([]string{session.ChallengeIdentifier, session.BusinessAction, session.SubjectIdentifier, session.FlowNonce}, "\x00")
}

func (p *ImageCaptchaChallengeStepProvider) issue(ctx context.Context, session *domain.ChallengeSession, step *domain.ChallengeStep, refresh bool) error {
	if p == nil || p.captcha == nil {
		return fmt.Errorf("image captcha provider is not fully configured")
	}
	if session == nil || step == nil {
		return apperrors.Params("challenge session或step不能为空")
	}
	state := session.EnsureSessionContext()
	key := captchaContextKey(step)
	changes, _ := strconv.Atoi(valueString(state[key+".changes"]))
	outcome := "issued"
	if refresh {
		changes++
		outcome = "refreshed"
	}
	risk, _ := state["riskContext"].(map[string]any)
	ua := strings.ToLower(valueString(risk["userAgent"]))
	numeric := step.RequestCaptchaAudio || strings.Contains(ua, "mobile") || strings.Contains(ua, "android") || strings.Contains(ua, "iphone")
	enhanced := step.AttemptNumber > 0 || changes >= 2
	code, img, err := p.captcha.Generate(ctx, enhanced, numeric)
	for err == nil && code == valueString(state[key]) {
		code, img, err = p.captcha.Generate(ctx, enhanced, numeric)
	}
	if err != nil {
		return err
	}
	expires := time.Now().UTC().Add(2 * time.Minute)
	if session.ExpiresAt != nil && session.ExpiresAt.Before(expires) {
		expires = *session.ExpiresAt
	}
	var puzzle map[string]any
	var solution, audio string
	if step.RequestCaptchaAudio {
		audio, err = challengeinfra.CaptchaAudio(code)
		if err != nil {
			return err
		}
	} else if enhanced {
		puzzle, solution, err = challengeinfra.GeneratePuzzle()
		if err != nil {
			// The existing enhanced image is an independently verifiable fallback.
			countCaptcha(ctx, "puzzle_unavailable")
		}
	}
	state[key] = code
	delete(state, key+".puzzle")
	if puzzle != nil {
		state[key+".puzzle"] = solution
	}
	state[key+".binding"] = captchaBinding(session)
	state[key+".changes"] = strconv.Itoa(changes)
	hints := step.EnsureUserInterfaceHints()
	delete(hints, "puzzle")
	delete(hints, "audio")
	if puzzle != nil {
		hints["puzzle"] = puzzle
	}
	if audio != "" {
		hints["audio"] = audio
	}
	hints["captchaExpiresAt"] = expires.Format(time.RFC3339Nano)
	hints["captchaNumeric"] = numeric
	hints["codeImage"] = img
	countCaptcha(ctx, outcome)
	hints["imageType"] = "base64"
	hints["refreshable"] = true
	return nil
}

func (p *ImageCaptchaChallengeStepProvider) Verify(ctx context.Context, session *domain.ChallengeSession, step *domain.ChallengeStep, payload map[string]any) (bool, error) {
	if p == nil || p.captcha == nil {
		return false, fmt.Errorf("image captcha provider is not fully configured")
	}
	if session == nil || step == nil {
		return false, apperrors.Params("challenge session或step不能为空")
	}
	state := session.EnsureSessionContext()
	key := captchaContextKey(step)
	expected := valueString(state[key])
	bound := valueString(state[key+".binding"]) == captchaBinding(session)
	solution := valueString(state[key+".puzzle"])
	delete(state, key+".puzzle")
	delete(step.UserInterfaceHints, "puzzle")
	delete(step.UserInterfaceHints, "audio")
	delete(state, key)
	delete(state, key+".binding")
	delete(step.UserInterfaceHints, "codeImage")
	expires, err := time.Parse(time.RFC3339Nano, valueString(step.UserInterfaceHints["captchaExpiresAt"]))
	if err != nil || !time.Now().Before(expires) {
		countCaptcha(ctx, "expired")
		return false, nil
	}
	input := payloadString(payload, "captchaCode")
	if bound && expected != "" && (p.captcha.Verify(expected, input) || challengeinfra.VerifyPuzzle(solution, input)) {
		countCaptcha(ctx, "passed")
		return true, nil
	}
	countCaptcha(ctx, "failed")
	return false, nil
}

func captchaContextKey(step *domain.ChallengeStep) string {
	return "captcha.code." + step.StepIdentifier
}
