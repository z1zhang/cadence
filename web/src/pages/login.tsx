import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Link, useNavigate } from "@tanstack/react-router";
import { CreditCard } from "lucide-react";

import { useTranslation } from "react-i18next";

import { api, errorText, type User } from "@/api/client";
import { useAuth } from "@/auth";
import { Button, Card, FieldError, Input, Label } from "@/components/ui";

const loginSchema = z.object({
  email: z.string().email("Enter a valid email address"),
  password: z.string().min(1, "Enter your password"),
});

type LoginForm = z.infer<typeof loginSchema>;

export function LoginPage() {
  const { t } = useTranslation();
  const { setUser } = useAuth();
  const navigate = useNavigate({ from: "/login" });
  const {
    register,
    handleSubmit,
    setError,
    formState: { errors, isSubmitting },
  } = useForm<LoginForm>({ resolver: zodResolver(loginSchema) });

  const onSubmit = async (values: LoginForm) => {
    const { data, error } = await api.POST("/auth/login", {
      body: values,
    });
    if (error || !data?.user) {
      setError("password", {
        message: errorText(error, "Email or password is incorrect."),
      });
      return;
    }
    setUser(data.user as User);
    void navigate({ to: "/subscriptions" });
  };

  return (
    <main className="flex min-h-screen items-center justify-center p-4">
      <Card className="w-full max-w-sm">
        <div className="flex flex-col items-center gap-2 px-6 pt-8">
          <CreditCard className="h-8 w-8" aria-hidden />
          <h1 className="text-lg font-semibold">{t('login.title')}</h1>
          <p className="text-sm text-muted-foreground">{t('login.subtitle')}</p>
        </div>
        <form
          className="flex flex-col gap-4 px-6 pb-6 pt-6"
          onSubmit={(e) => void handleSubmit(onSubmit)(e)}
        >
          <div>
            <Label htmlFor="email">{t('login.email')}</Label>
            <Input id="email" type="email" autoComplete="email" {...register("email")} />
            <FieldError>{errors.email?.message}</FieldError>
          </div>
          <div>
            <Label htmlFor="password">{t('login.password')}</Label>
            <Input
              id="password"
              type="password"
              autoComplete="current-password"
              {...register("password")}
            />
            <FieldError>{errors.password?.message}</FieldError>
          </div>
          <Button type="submit" disabled={isSubmitting} className="mt-2">
            {isSubmitting ? t('login.submitting') : t('login.submit')}
          </Button>
          <p className="text-center text-sm text-muted-foreground">
            {t('login.noAccount')}{" "}
            <Link to="/register" className="font-medium underline underline-offset-4">
              {t('login.createOne')}
            </Link>
          </p>
        </form>
      </Card>
    </main>
  );
}
