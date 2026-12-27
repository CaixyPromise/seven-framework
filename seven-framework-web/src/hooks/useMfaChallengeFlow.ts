import { useCallback, useRef, useState } from 'react';
import {
  getChallenge,
  refreshChallenge,
  respondChallenge,
  type RespondChallengeResponse,
} from '@/api/challengeController';
import { supportsPasskey } from '@/lib/security/webauthn';
import { activeMethods, deadline, isExpired, snapshot } from './challenge-state.js';
import { startMfaChallenge, type MfaBusinessAction } from '@/api/mfaController';
import { resolveSemanticErrorMessage } from '@/lib/http/error-semantics';
import type { ApiResponse, ChallengeRequiredPayload } from '@/lib/http/types';

export interface StartMfaFlowOptions {
  action: MfaBusinessAction;
  onRecoveryCodes?: (codes: string[]) => void;
  extensionContext?: Record<string, unknown>;
  requestedTimeToLiveSeconds?: number;
  flowNonce?: string;
}

export interface SubmitCurrentStepOptions {
  payload: Record<string, unknown>;
  stepIdentifier?: string;
}

interface UseMfaChallengeFlowOptions {
  onPassed?: (result: {
    proofToken?: string;
    flowNonce?: string;
    response: RespondChallengeResponse;
  }) => void | Promise<void>;
}

function readErrorMessage(error: unknown, fallback: string): string {
  const payload = (error as { payload?: ApiResponse<unknown> })?.payload;
  if (payload) {
    return resolveSemanticErrorMessage(payload, fallback);
  }
  const message = (error as { message?: string })?.message;
  return message || fallback;
}

function readChallengeFailureData(error: unknown): RespondChallengeResponse | null {
  const payload = (error as { payload?: ApiResponse<unknown> })?.payload;
  const data = payload?.data;
  if (!data || typeof data !== 'object') {
    return null;
  }
  const candidate = data as RespondChallengeResponse;
  if (!candidate.challengeState) {
    return null;
  }
  return {
    ...candidate,
    message: readErrorMessage(error, '验证失败'),
  };
}

type Session = ReturnType<typeof snapshot>;

export function useMfaChallengeFlow(options?: UseMfaChallengeFlowOptions) {
  const [challenge, setChallenge] = useState<Session | null>(null);
  const [selected, setSelected] = useState<string>();
  const [flowNonce, setFlowNonce] = useState<string | null>(null);
  const [lastResponse, setLastResponse] = useState<RespondChallengeResponse | null>(null);
  const [busy, setBusy] = useState(false);
  // A closed dialog may still have a response in flight when the next request opens.
  const generation = useRef(0);
  const pending = useRef(false);
  const onRecoveryCodes = useRef<StartMfaFlowOptions['onRecoveryCodes']>(undefined);

  const { availableSteps, currentStep } = activeMethods(challenge, selected, supportsPasskey());

  const reset = useCallback(() => {
    generation.current++;
    onRecoveryCodes.current = undefined;
    pending.current = false;
    setBusy(false);
    setChallenge(null);
    setSelected(undefined);
    setFlowNonce(null);
    setLastResponse(null);
  }, []);

  const openWithPayload = useCallback((payload: ChallengeRequiredPayload) => {
    reset();
    setChallenge(snapshot(payload));
    setFlowNonce(payload.flowNonce ?? null);
  }, [reset]);

  function finish(id: number) {
    if (id !== generation.current) return;
    pending.current = false;
    setBusy(false);
  }

  async function start(params: StartMfaFlowOptions) {
    if (pending.current || challenge) throw new Error('请先完成当前验证');
    const id = generation.current;
    pending.current = true;
    setBusy(true);
    try {
      const { data } = await startMfaChallenge({
        businessAction: params.action,
        extensionContext: params.extensionContext,
        requestedTimeToLiveSeconds: params.requestedTimeToLiveSeconds,
        flowNonce: params.flowNonce,
      });
      if (id !== generation.current || !data?.challengeIdentifier) {
        throw new Error('无法开始验证，请重试');
      }
      openWithPayload({ ...data, flowNonce: params.flowNonce });
      onRecoveryCodes.current = params.onRecoveryCodes;
      return data;
    } finally {
      finish(id);
    }
  }

  function switchStep(stepIdentifier: string) {
    if (pending.current || !availableSteps.some((s) => s.stepIdentifier === stepIdentifier)) return;
    setSelected(stepIdentifier);
    setLastResponse(null);
  }

  async function runStep(operation: 'refresh' | 'submit', params?: SubmitCurrentStepOptions, captchaAudio = false) {
    const identifier = challenge?.challengeIdentifier;
    const stepIdentifier = currentStep?.stepIdentifier;
    if (!identifier || !stepIdentifier || pending.current) return;
    const id = generation.current;
    pending.current = true;
    setBusy(true);
    try {
      if (operation === 'refresh') {
        const { data } = await refreshChallenge(identifier, { stepIdentifier, captchaAudio });
        if (id !== generation.current) return;
        if (data?.challengeIdentifier !== identifier) throw new Error('刷新失败，请重试');
        setChallenge(snapshot(data));
        setSelected(stepIdentifier);
        setLastResponse(null);
        return;
      }

      const { data } = await respondChallenge(identifier, { stepIdentifier, payload: params?.payload });
      if (id !== generation.current) return;
      if (data?.challengeState === 'PASSED') {
        // Release the dialog before resolving the queued request or refetching profile data.
        const showCodes = onRecoveryCodes.current;
        reset();
        if (data.recoveryCodes?.length) showCodes?.(data.recoveryCodes);
        await options?.onPassed?.({ proofToken: data.proofToken, flowNonce: flowNonce ?? undefined, response: data });
        return;
      }
      if (data?.challengeState === 'PENDING' && data.nextStepIdentifier) {
        // The previous step is consumed. Never submit it again if the snapshot fails.
        setSelected(data.nextStepIdentifier);
        setLastResponse(null);
        try {
          const next = await getChallenge(identifier);
          if (id !== generation.current) return;
          if (next.data?.challengeIdentifier !== identifier) throw new Error();
          const updated = snapshot(next.data);
          const { currentStep: nextStep } = activeMethods(updated, data.nextStepIdentifier);
          if (nextStep?.stepIdentifier !== data.nextStepIdentifier) throw new Error();
          setChallenge(updated);
        } catch {
          if (id === generation.current) setLastResponse({ challengeState: 'EXPIRED' });
        }
        return;
      }
      setLastResponse({ challengeState: data?.challengeState === 'FAILED' ? 'FAILED' : 'EXPIRED' });
    } catch (error) {
      if (id !== generation.current) return;
      const payload = (error as { payload?: ApiResponse<ChallengeRequiredPayload> }).payload;
      if (payload?.code === 40120 && payload.data?.challengeIdentifier) {
        openWithPayload({ ...payload.data, flowNonce: payload.data.flowNonce ?? flowNonce ?? undefined });
        return;
      }
      const failure = readChallengeFailureData(error);
      if (isExpired(payload)) {
        setLastResponse({ challengeState: 'EXPIRED' });
        return;
      }
      if (!failure) {
        const details = payload?.data as { cooldownSeconds?: number } | undefined;
        const resendAt = deadline(Date.now(), details?.cooldownSeconds);
        if (operation === 'refresh' && resendAt) {
          setChallenge((previous) => previous && ({
            ...previous,
            steps: previous.steps.map((step) => step.stepIdentifier === stepIdentifier
              ? { ...step, resendAt } : step),
          }));
        }
        setLastResponse(null);
        throw new Error(readErrorMessage(error, '操作失败，请重试'));
      }
      const exhausted = failure.remainingAttemptCount === 0;
      if (!exhausted && operation === 'submit' && currentStep?.challengeType === 'IMAGE_CAPTCHA') {
        // A wrong answer consumes the image even when more attempts remain.
        setChallenge((previous) => previous && ({
          ...previous,
          steps: previous.steps.map((step) => step.stepIdentifier === stepIdentifier
            ? { ...step, userInterfaceHints: { ...step.userInterfaceHints, codeImage: '' } } : step),
        }));
        const updated = await refreshChallenge(identifier, { stepIdentifier });
        if (id !== generation.current) return;
        if (updated.data?.challengeIdentifier !== identifier) throw new Error('请重新获取验证码');
        setChallenge(snapshot(updated.data));
        setLastResponse(failure);
        return;
      }
      const retryAt = deadline(Date.now(), failure.cooldownSeconds);
      setChallenge((previous) => previous && ({
        ...previous,
        steps: previous.steps.map((step) => step.stepIdentifier === stepIdentifier
          ? { ...step, retryAt, remainingAttemptCount: failure.remainingAttemptCount,
            stepState: exhausted ? 'LOCKED' : step.stepState }
          : step),
      }));
      setSelected(exhausted ? failure.nextStepIdentifier : stepIdentifier);
      setLastResponse(exhausted && failure.challengeState === 'PENDING'
        ? { message: '此方式的验证次数已用完，请换一种方式。' }
        : failure);
    } finally {
      finish(id);
    }
  }

  return {
    challenge, currentStep, availableSteps, flowNonce, lastResponse, busy,
    isActive: Boolean(challenge?.challengeIdentifier),
    start, openWithPayload, switchStep, reset,
    refreshCurrentStep: (audio = false) => runStep('refresh', undefined, audio),
    submitCurrentStep: (params: SubmitCurrentStepOptions) => runStep('submit', params),
  };
}
