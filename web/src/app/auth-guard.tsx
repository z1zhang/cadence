import { useEffect } from "react";
import { Outlet, useLocation, useNavigate } from "react-router";

import { useAuth } from "@/auth";

/** Blocks the /app tree until the session check resolves. */
export function AuthGuard() {
  const { state } = useAuth();
  const navigate = useNavigate();
  const location = useLocation();

  useEffect(() => {
    if (state.status === "anonymous") {
      const redirect = encodeURIComponent(location.pathname);
      void navigate(`/login?redirect=${redirect}`, { replace: true });
    }
  }, [state.status, navigate, location.pathname]);

  if (state.status !== "authenticated") {
    return (
      <div className="flex h-dvh items-center justify-center">
        <p className="text-muted-foreground animate-pulse text-sm">…</p>
      </div>
    );
  }
  return <Outlet />;
}
