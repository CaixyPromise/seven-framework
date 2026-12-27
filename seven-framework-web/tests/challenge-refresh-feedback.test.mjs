import assert from 'node:assert/strict';
import test from 'node:test';
import { activeMethods, deadline, isExpired, snapshot } from '../src/hooks/challenge-state.js';

const password = { stepIdentifier: 'password', stepState: 'IN_PROGRESS' };
const email = {
  stepIdentifier: 'email', stepState: 'IN_PROGRESS',
  userInterfaceHints: { resendCooldownSeconds: 30 },
};

test('expired refresh is terminal and a failed send invents no resend cooldown', () => {
  assert.ok(isExpired({ code: 40400 }));
  assert.ok(isExpired({ code: 50001, message: '挑战已过期' }));
  assert.ok(isExpired({ data: { challengeState: 'EXPIRED' } }));
  assert.equal(isExpired({ code: 42900 }), false);
  assert.equal(deadline(5000, undefined), 0);
  assert.equal(deadline(5000, -1), 0);
  assert.equal(deadline(5000, 12), 17000);
});

test('email refresh stays on the selected method and allows immediate verification', () => {
  const session = snapshot({ steps: [password, email], recommendedStepIdentifier: 'password' }, 1000);
  const { currentStep } = activeMethods(session, 'email');
  assert.equal(currentStep.stepIdentifier, 'email');
  assert.equal(currentStep.resendAt, 31000);
  assert.equal(currentStep.retryAt, 0);
});

test('switching away and back preserves independent cooldown deadlines', () => {
  const session = snapshot({ steps: [password, { ...email, cooldownSeconds: 3 }] }, 1000);
  assert.equal(activeMethods(session, 'password').currentStep.retryAt, 0);
  const { currentStep } = activeMethods(session, 'email');
  assert.equal(currentStep.retryAt, 4000);
  assert.equal(currentStep.resendAt, 31000);
});

test('locked and completed methods cannot be selected even if still recommended', () => {
  const steps = [{ ...password, stepState: 'LOCKED' }, { ...email, stepState: 'COMPLETED' }];
  const session = snapshot({ steps, recommendedStepIdentifier: 'password' });
  assert.equal(activeMethods(session, 'email').currentStep, null);
  const next = snapshot({ ...session, steps: [...steps, { ...password, stepIdentifier: 'otp' }] });
  assert.equal(activeMethods(next, 'email').currentStep.stepIdentifier, 'otp');
});

test('unavailable browser passkeys only fall back to eligible alternatives', () => {
  const key = { stepIdentifier: 'key', challengeType: 'WEBAUTHN_PASSKEY_ASSERTION', stepState: 'IN_PROGRESS' };
  const otp = { stepIdentifier: 'otp', challengeType: 'TIME_BASED_ONE_TIME_PASSWORD', stepState: 'IN_PROGRESS' };
  const future = { ...password, stepState: 'PENDING' };
  const session = snapshot({ steps: [key, otp, future], recommendedStepIdentifier: 'key' });
  assert.equal(activeMethods(session, undefined, true).currentStep.stepIdentifier, 'key');
  assert.equal(activeMethods(session, 'key', false).currentStep.stepIdentifier, 'otp');
  assert.equal(activeMethods(snapshot({ steps: [key, future] }), undefined, false).currentStep, null);
});
