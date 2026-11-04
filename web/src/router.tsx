import {
  createRootRoute,
  createRoute,
  createRouter,
  Outlet,
  redirect,
} from "@tanstack/react-router";

import { AppLayout } from "@/pages/app-layout";
import { DashboardPage } from "@/pages/dashboard";
import { LoginPage } from "@/pages/login";
import { RegisterPage } from "@/pages/register";
import { SubscriptionsPage } from "@/pages/subscriptions";
import { SubscriptionNewPage } from "@/pages/subscription-new";
import { SubscriptionDetailPage } from "@/pages/subscription-detail";

const rootRoute = createRootRoute({
  component: () => <Outlet />,
});

const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/login",
  component: LoginPage,
});

// "/" has no page of its own — the app lives at /subscriptions, which
// bounces anonymous visitors to /login.
const indexRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/",
  beforeLoad: () => {
    throw redirect({ to: "/overview" });
  },
});

const registerRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/register",
  component: RegisterPage,
});

// The /app tree requires a session. The guard lives in AppLayout (auth
// state is React context, not router context) — it redirects anonymous
// visitors to /login once the session check resolves.
const appRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: "app",
  component: AppLayout,
});

const overviewRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/overview",
  component: DashboardPage,
});

const subscriptionsRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/subscriptions",
  component: SubscriptionsPage,
});

const subscriptionNewRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/subscriptions/new",
  component: SubscriptionNewPage,
});

const subscriptionDetailRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/subscriptions/$id",
  component: SubscriptionDetailPage,
});

const routeTree = rootRoute.addChildren([
  indexRoute,
  loginRoute,
  registerRoute,
  appRoute.addChildren([
    overviewRoute,
    subscriptionsRoute,
    subscriptionNewRoute,
    subscriptionDetailRoute,
  ]),
]);

export const router = createRouter({ routeTree });

declare module "@tanstack/react-router" {
  interface Register {
    router: typeof router;
  }
}
