import { createBrowserRouter, Navigate, RouterProvider, useLocation, useParams } from "react-router";

import { AuthGuard } from "./auth-guard";
import { RouteError } from "./route-error";
import { RouteFallback } from "./route-fallback";
import { AppShell } from "@/components/layout/AppShell";
import { NotFoundPage } from "@/features/error/NotFoundPage";
import { TooltipProvider } from "@/components/ui/tooltip";

/** Payments are a tab on the subscriptions page now. */
function PaymentsRedirect() {
  const location = useLocation();
  const params = new URLSearchParams(location.search);
  params.set("tab", "payments");
  return <Navigate to={`/subscriptions?${params.toString()}`} replace />;
}

/** Legacy detail URLs open the subscriptions list's detail dialog. */
function SubscriptionDetailRedirect() {
  const { id } = useParams();
  return <Navigate to={`/subscriptions?view=${id ?? ""}`} replace />;
}

// Route-level code splitting (blueprint §10.9): every page module
// exports `Component`; react-router lazy-loads them.

export function AppRouter() {
  const router = createBrowserRouter([
    {
      // Pathless boundary: any render/loader error below renders the
      // friendly error page instead of react-router's developer screen.
      errorElement: <RouteError />,
      HydrateFallback: RouteFallback,
      children: [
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
                // Details are a dialog on the list page; old URLs redirect.
                {
                  path: "/subscriptions/:id",
                  element: <SubscriptionDetailRedirect />,
                },
                // Editing happens in a dialog on the list/detail pages now.
                {
                  path: "/subscriptions/:id/edit",
                  element: <Navigate to="/subscriptions" replace />,
                },
                {
                  path: "/equipment",
                  lazy: () => import("@/features/equipment/EquipmentPage"),
                },
                { path: "/payments", element: <PaymentsRedirect /> },
                {
                  path: "/categories",
                  lazy: () => import("@/features/categories/CategoriesPage"),
                },
                {
                  path: "/settings",
                  lazy: () => import("@/features/settings/SettingsPage"),
                },
                {
                  path: "/automation",
                  lazy: () => import("@/features/automation/AutomationPage"),
                },
                // Payment methods were removed; old links land on the list.
                { path: "/payment-methods", element: <Navigate to="/subscriptions" replace /> },
                // Legacy deep links collapse onto the unified settings page.
                { path: "/settings/currency", element: <Navigate to="/settings" replace /> },
                // Reminders moved to the automation page.
                { path: "/settings/reminders", element: <Navigate to="/automation" replace /> },
                { path: "/settings/data", element: <Navigate to="/settings" replace /> },
                { path: "*", element: <NotFoundPage /> },
              ],
            },
          ],
        },
      ],
    },
  ]);

  return (
    <TooltipProvider delayDuration={200}>
      <RouterProvider router={router} />
    </TooltipProvider>
  );
}
