import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Link, useNavigate } from "@tanstack/react-router";
import { CreditCard } from "lucide-react";

import { useTranslation } from "react-i18next";

import { api, errorText, type User } from "@/api/client";
import { useAuth } from "@/auth";
import { Button, Card, FieldError, Input, Label } from "@/components/ui";

const registerSchema = z.object({
  email: z.string().email("Enter a valid email address"),
  password: z
    .string()
    .min(8, "At least 8 characters")
    .max(72, "At most 72 characters")
    .regex(/[A-Za-z]/, "Must contain a letter")
    .regex(/[0-9]/, "Must contain a digit"),
  display_name: z.string().max(100, "At most 100 characters").optional(),
});

type RegisterForm = z.infer<typeof registerSchema>;

export function RegisterPage() {
  const { t } = useTranslation();
  const { setUser } = useAuth();
  const navigate = useNavigate({ from: "/register" });
  const {
    register,
    handleSubmit,
    setError,
    formState: { errors, isSubmitting },
  } = useForm<RegisterForm>({ resolver: zodResolver(registerSchema) });

  const onSubmit = async (values: RegisterForm) => {
    const { data, error } = await api.POST("/auth/register", {
      body: values,
    });
    if (error || !data?.user) {
      setError("root", { message: errorText(error) });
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
          <h1 className="text-lg font-semibold">{t('register.title')}</h1>
          <p className="text-sm text-muted-foreground">{t('register.subtitle')}</p>
        </div>
        <form
          className="flex flex-col gap-4 px-6 pb-6 pt-6"
          onSubmit={(e) => void handleSubmit(onSubmit)(e)}
        >
          <FieldError>{errors.root?.message}</FieldError>
          <div>
            <Label htmlFor="email">{t('register.email')}</Label>
            <Input id="email" type="email" autoComplete="email" {...register("email")} />
            <FieldError>{errors.email?.message}</FieldError>
          </div>
          <div>
            <Label htmlFor="password">{t('register.password')}</Label>
            <Input
              id="password"
              type="password"
              autoComplete="new-password"
              {...register("password")}
            />
            <FieldError>{errors.password?.message}</FieldError>
          </div>
          <div>
            <Label htmlFor="display_name">{t('register.displayName')}</Label>
            <Input id="display_name" autoComplete="name" {...register("display_name")} />
            <FieldError>{errors.display_name?.message}</FieldError>
          </div>
          <Button type="submit" disabled={isSubmitting} className="mt-2">
            {isSubmitting ? t('register.submitting') : t('register.submit')}
          </Button>
          <p className="text-center text-sm text-muted-foreground">
            {t('register.alreadyRegistered')}{" "}
            <Link to="/login" className="font-medium underline underline-offset-4">
              {t('register.signIn')}
            </Link>
          </p>
        </form>
      </Card>
    </main>
  );
}
