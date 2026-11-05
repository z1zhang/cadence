import { useMemo } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Link, useNavigate, useSearchParams } from "react-router";
import { useTranslation } from "react-i18next";
import { CreditCardIcon } from "lucide-react";

import { api, errorText, type User } from "@/lib/api-client";
import { useAuth } from "@/auth";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

// Schema messages are translated (zod defaults leak English).
function buildSchema(t: (k: string) => string) {
  return z.object({
    email: z.string().min(1, t("errors.required")),
    password: z.string().min(1, t("errors.required")),
  });
}

type LoginForm = z.infer<ReturnType<typeof buildSchema>>;

export function LoginPage() {
  const { t } = useTranslation();
  const { setUser } = useAuth();
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const loginSchema = useMemo(() => buildSchema(t), [t]);
  const {
    register,
    handleSubmit,
    setError,
    formState: { errors, isSubmitting },
  } = useForm<LoginForm>({ resolver: zodResolver(loginSchema) });

  const onSubmit = async (values: LoginForm) => {
    const { data, error } = await api.POST("/auth/login", { body: values });
    if (error || !data?.user) {
      setError("password", {
        message: errorText(error, "Email or password is incorrect."),
      });
      return;
    }
    setUser(data.user as User);
    const redirect = params.get("redirect");
    void navigate(redirect && redirect.startsWith("/") ? redirect : "/overview", {
      replace: true,
    });
  };

  return (
    <main className="bg-muted/40 flex min-h-dvh items-center justify-center p-4">
      <Card className="w-full max-w-sm gap-4">
        <CardHeader className="items-center text-center">
          <div className="bg-primary text-primary-foreground mx-auto mb-2 flex size-10 items-center justify-center rounded-lg">
            <CreditCardIcon className="size-5" aria-hidden />
          </div>
          <CardTitle className="text-xl">{t("login.title")}</CardTitle>
          <CardDescription>{t("login.subtitle")}</CardDescription>
        </CardHeader>
        <CardContent>
          <form
            className="flex flex-col gap-4"
            onSubmit={(e) => void handleSubmit(onSubmit)(e)}
          >
            <div className="flex flex-col gap-2">
              <Label htmlFor="email">{t("login.email")}</Label>
              <Input
                id="email"
                type="email"
                autoComplete="email"
                aria-invalid={!!errors.email}
                {...register("email")}
              />
              {errors.email && <p className="text-destructive text-sm">{errors.email.message}</p>}
            </div>
            <div className="flex flex-col gap-2">
              <Label htmlFor="password">{t("login.password")}</Label>
              <Input
                id="password"
                type="password"
                autoComplete="current-password"
                aria-invalid={!!errors.password}
                {...register("password")}
              />
              {errors.password && <p className="text-destructive text-sm">{errors.password.message}</p>}
            </div>
            <Button type="submit" disabled={isSubmitting} className="mt-2 w-full">
              {isSubmitting ? t("login.submitting") : t("login.submit")}
            </Button>
          </form>
          <p className="text-muted-foreground mt-6 text-center text-sm">
            {t("login.noAccount")}{" "}
            <Link to="/register" className="text-foreground font-medium underline underline-offset-4">
              {t("login.createOne")}
            </Link>
          </p>
        </CardContent>
      </Card>
    </main>
  );
}

export const Component = LoginPage;
