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
            // Creation happens in a dialog on the list page now.
            { path: "/subscriptions/new", element: <Navigate to="/subscriptions" replace /> },
            {
              path: "/subscriptions/:id",
              lazy: () => import("@/features/subscriptions/SubscriptionDetailPage"),
            },
            // Editing happens in a dialog on the list/detail pages now.
            {
              path: "/subscriptions/:id/edit",
              element: <Navigate to="/subscriptions" replace />,
            },
            {
              path: "/payments",
              lazy: () => import("@/features/payments/PaymentsPage"),
            },
            {
              path: "/categories",
              lazy: () => import("@/features/categories/CategoriesPage"),
            },
            {
              path: "/payment-methods",
              lazy: () => import("@/features/paymentmethods/PaymentMethodsPage"),
            },
            {
              path: "/settings",
              lazy: () => import("@/features/settings/SettingsPage"),
            },
            // Legacy deep links collapse onto the unified settings page.
            { path: "/settings/currency", element: <Navigate to="/settings" replace /> },
            { path: "/settings/reminders", element: <Navigate to="/settings" replace /> },
            { path: "/settings/data", element: <Navigate to="/settings" replace /> },
          ],
        },
      ],
    },
  ]);

  return <RouterProvider router={router} />;
}
