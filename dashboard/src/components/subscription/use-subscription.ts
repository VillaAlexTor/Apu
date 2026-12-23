"use client";

import { useCallback, useEffect, useState } from "react";
import { APIError, getSubscription, type Subscription } from "@/lib/api";
import { errorMessage } from "@/components/family/family-controls";

// Each workspace is keyed by tenant. Never keep another organization's data in view.
export function useSubscription(tenantId: string, platform: boolean) {
  const [snapshot, setSnapshot] = useState<Subscription | null>(null);
  const [failure, setFailure] = useState("");
  const [revision, setRevision] = useState(0);

  const refresh = useCallback(() => {
    setSnapshot(null);
    setFailure("");
    setRevision((n) => n + 1);
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    getSubscription(tenantId, platform, controller.signal).then((data) => {
      if (!controller.signal.aborted) setSnapshot(data);
    }).catch((error) => {
      if (controller.signal.aborted) return;
      if (error instanceof APIError && error.status === 401) window.location.replace("/");
      setFailure(errorMessage(error));
    });
    return () => controller.abort();
  }, [tenantId, platform, revision]);

  return { snapshot, failure, refresh, setSnapshot };
}

export type SubscriptionState = ReturnType<typeof useSubscription>;
