import { createContext, useCallback, useContext, useEffect, useState } from "react";
import type { ReactNode } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { api, type User } from "@/lib/api-client";

type AuthState =
  | { status: "loading" }
  | { status: "authenticated"; user: User }
  | { status: "anonymous" };

type AuthContextValue = {
  state: AuthState;
  setUser: (user: User) => void;
  refresh: () => Promise<User | null>;
  logout: () => Promise<void>;
};

const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<AuthState>({ status: "loading" });
  const queryClient = useQueryClient();

  const refresh = useCallback(async (): Promise<User | null> => {
    const { data, error } = await api.GET("/auth/session");
    if (error || !data?.user) {
      setState({ status: "anonymous" });
      return null;
    }
    setState({ status: "authenticated", user: data.user });
    return data.user;
  }, []);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  const setUser = useCallback((user: User) => {
    setState({ status: "authenticated", user });
  }, []);

  const logout = useCallback(async () => {
    await api.POST("/auth/logout");
    queryClient.clear();
    setState({ status: "anonymous" });
  }, [queryClient]);

  return (
    <AuthContext.Provider value={{ state, setUser, refresh, logout }}>
      {children}
    </AuthContext.Provider>
  );
}

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) throw new Error("useAuth must be used inside AuthProvider");
  return ctx;
}
