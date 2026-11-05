import { createBrowserRouter, Navigate, RouterProvider } from "react-router";

import { AuthGuard } from "./auth-guard";
import { AppShell } from "@/components/layout/AppShell";

// Route-level code splitting (blueprint §10.9): every page module
// exports `Component`; react-router lazy-loads them.

export function AppRouter() {
  const router = createBrowserRouter([
    {
      path: "/login",
      lazy: () => import("@/features/auth/LoginPage"),
    },
    {
      path: "/register",
      lazy: () => import("@/features/auth/RegisterPage"),
    },
    {
      path: "/",
      element: <Navigate to="/overview" replace />,
    },
    {
      element: <AuthGuard />,
      children: [
        {
          element: <AppShell />,
          children: [
            { path: "/overview", lazy: () => import("@/features/dashboard/DashboardPage") },
            {
              path: "/subscriptions",
              lazy: () => import("@/features/subscriptions/SubscriptionsPage"),
            },
            {
              path: "/subscriptions/new",
              lazy: () => import("@/features/subscriptions/SubscriptionNewPage"),
            },
            {
              path: "/subscriptions/:id",
              lazy: () => import("@/features/subscriptions/SubscriptionDetailPage"),
            },
            {
              path: "/settings/currency",
              lazy: () => import("@/features/settings/CurrencySettingsPage"),
            },
          ],
        },
      ],
    },
  ]);

  return <RouterProvider router={router} />;
}
