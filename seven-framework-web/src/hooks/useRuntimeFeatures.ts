import { isRuntimeFeatureEnabled, RUNTIME_FEATURE_CODES } from '@/lib/navigation/runtimeFeaturePolicy';
import { useQuery } from '@tanstack/react-query';

import {
  getRuntimeFeatures,
  SAFE_RUNTIME_FEATURES,
} from '@/api/runtimeFeaturesController';

export const RUNTIME_FEATURES_QUERY_KEY = ['runtime-features'] as const;

export function useRuntimeFeatures(options?: { enabled?: boolean }) {
  return useQuery({
    queryKey: RUNTIME_FEATURES_QUERY_KEY,
    queryFn: getRuntimeFeatures,
    enabled: options?.enabled ?? true,
    staleTime: 60 * 1000,
    retry: 0,
  });
}

export function useRuntimeFeature(key: keyof typeof RUNTIME_FEATURE_CODES) {
  const { data } = useRuntimeFeatures();
  return isRuntimeFeatureEnabled(data, RUNTIME_FEATURE_CODES[key]);
}

export function useSafeRuntimeFeatures(options?: { enabled?: boolean }) {
  const query = useRuntimeFeatures(options);
  return {
    ...query,
    safeData: query.data ?? SAFE_RUNTIME_FEATURES,
  };
}
