import React, { memo, useMemo, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  ArrowLeft,
  ArrowRight,
  Building2,
  Loader2,
  ShieldCheck,
  UserCog,
} from "lucide-react";
import { toast } from "sonner";
import { api, apiErrorMessage } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { type Institution, saveLastInstitution } from "@/lib/institutions";
import { InstitutionAvatar } from "./institution-avatar";

const INSTITUTION_TYPES: Institution["type"][] = [
  "K-12 Campus",
  "University",
  "Autonomous",
  "International School",
];

const GRADIENT_PRESETS = [
  { label: "Blue / Indigo", value: "from-blue-500 to-indigo-600" },
  { label: "Emerald / Teal", value: "from-emerald-500 to-teal-600" },
  { label: "Rose / Pink", value: "from-rose-500 to-pink-600" },
  { label: "Violet / Purple", value: "from-violet-500 to-purple-600" },
  { label: "Amber / Orange", value: "from-amber-500 to-orange-600" },
];

const CURRENT_YEAR = new Date().getFullYear();
const DOMAIN_PATTERN = /^[a-z0-9-]+(\.[a-z0-9-]+)+$/;
const STOP_WORDS = new Set(["of", "and", "the", "for", "at", "in"]);
const EMAIL_PATTERN = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;
// Matches the server's rule for the administrator's password
const MIN_PASSWORD_LENGTH = 12;

interface FormState {
  name: string;
  shortName: string;
  campus: string;
  city: string;
  type: Institution["type"];
  code: string;
  domain: string;
  established: string;
  gradient: string;
  adminName: string;
  adminEmail: string;
  adminPassword: string;
  adminPasswordConfirm: string;
}

const INITIAL_FORM: FormState = {
  name: "",
  shortName: "",
  campus: "",
  city: "",
  type: "University",
  code: "",
  domain: "",
  established: "",
  gradient: GRADIENT_PRESETS[0].value,
  adminName: "",
  adminEmail: "",
  adminPassword: "",
  adminPasswordConfirm: "",
};

/** "Horizon Institute of Technology" → "HIT-01" */
function suggestCode(name: string): string {
  const initials = name
    .replace(/[^A-Za-z\s]/g, "")
    .split(/\s+/)
    .filter((w) => w && !STOP_WORDS.has(w.toLowerCase()))
    .slice(0, 4)
    .map((w) => w[0].toUpperCase())
    .join("");
  return initials ? `${initials}-01` : "";
}

function normalizeDomain(input: string): string {
  return input
    .trim()
    .toLowerCase()
    .replace(/^https?:\/\//, "")
    .replace(/^www\./, "")
    .replace(/\/.*$/, "");
}

/**
 * Returns the first validation problem, or undefined when the form is good to
 * submit. Whether the code or domain is taken is the server's to say (409):
 * the directory is never downloaded to check.
 */
function validate(form: FormState): string | undefined {
  if (!form.name.trim()) return "Institution full name is required.";
  if (!form.shortName.trim()) return "Short display name is required.";
  if (!form.campus.trim() || !form.city.trim())
    return "Campus / branch and city are required.";
  if (!form.code.trim()) return "Campus code is required.";
  const domain = normalizeDomain(form.domain);
  if (!DOMAIN_PATTERN.test(domain))
    return "Enter a valid official domain (e.g. horizon.edu).";
  const year = Number(form.established);
  if (!Number.isInteger(year) || year < 1800 || year > CURRENT_YEAR)
    return `Founding year must be between 1800 and ${CURRENT_YEAR}.`;
  if (!form.adminName.trim()) return "Administrator name is required.";
  if (!EMAIL_PATTERN.test(form.adminEmail.trim()))
    return "Enter a valid administrator email.";
  if ([...form.adminPassword].length < MIN_PASSWORD_LENGTH)
    return `The administrator password must be at least ${MIN_PASSWORD_LENGTH} characters.`;
  if (form.adminPassword !== form.adminPasswordConfirm)
    return "The administrator passwords do not match.";
  return undefined;
}

function SectionHeading({
  icon: Icon,
  title,
  hint,
}: {
  icon: typeof Building2;
  title: string;
  hint: string;
}) {
  return (
    <div className="mb-4 flex items-center gap-3">
      <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-xl border border-[#1E447A]/15 bg-[#162749]/[0.06] text-[#1D3E73] dark:border-white/10 dark:bg-white/[0.06] dark:text-[#C8D8F2]">
        <Icon className="h-4 w-4" />
      </div>
      <div className="min-w-0">
        <p className="text-[11px] font-bold uppercase tracking-[0.14em] text-foreground">
          {title}
        </p>
        <p className="text-[11px] text-muted-foreground">{hint}</p>
      </div>
    </div>
  );
}

function Field({
  id,
  label,
  className,
  ...inputProps
}: {
  id: string;
  label: string;
  className?: string;
} & React.ComponentProps<typeof Input>) {
  return (
    <div className={`space-y-1.5 ${className ?? ""}`}>
      <Label
        htmlFor={id}
        className="text-[12px] font-semibold tracking-[0.01em] text-foreground/90"
      >
        {label}
      </Label>
      <Input
        id={id}
        className="h-11 rounded-xl border-slate-900/[0.11] bg-[#F8FAFD] text-sm shadow-[inset_0_1px_2px_rgba(15,23,42,0.03)] transition-all duration-150 hover:border-slate-900/20 focus-visible:border-[#1E447A] focus-visible:bg-background focus-visible:ring-4 focus-visible:ring-[#1E447A]/10 dark:border-white/[0.12] dark:bg-white/[0.03] dark:focus-visible:border-[#6B96D6] dark:focus-visible:ring-[#6B96D6]/15"
        {...inputProps}
      />
    </div>
  );
}

export const RegisterInstitutionStep = memo(function RegisterInstitutionStep({
  onCancel,
  onSuccess,
}: {
  onCancel: () => void;
  /** Registered, but not signed in: back to the sign-in form for it */
  onSuccess: (inst: Institution, adminEmail: string) => void;
}) {
  const { login } = useAuth();
  const [form, setForm] = useState<FormState>(INITIAL_FORM);
  const [codeEdited, setCodeEdited] = useState(false);
  const [isSubmitting, setIsSubmitting] = useState(false);

  const update = <K extends keyof FormState>(key: K, value: FormState[K]) =>
    setForm((prev) => ({ ...prev, [key]: value }));

  // Keep suggesting a code from the name until the admin types their own
  const handleNameChange = (name: string) =>
    setForm((prev) => ({
      ...prev,
      name,
      code: codeEdited ? prev.code : suggestCode(name),
    }));

  const preview = useMemo<Institution>(
    () => ({
      id: 0,
      name: form.name.trim() || "Horizon Institute of Technology",
      shortName: form.shortName.trim() || "Horizon",
      code: form.code.trim().toUpperCase() || "HIT-01",
      type: form.type,
      city: form.city.trim() || "City",
      campus: form.campus.trim() || "Main Campus",
      domain: normalizeDomain(form.domain) || "horizon.edu",
      established: Number(form.established) || CURRENT_YEAR,
      motto: "",
      gradient: form.gradient,
    }),
    [form],
  );

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (isSubmitting) return;
    const problem = validate(form);
    if (problem) {
      toast.error("Please review your registration", { description: problem });
      return;
    }

    setIsSubmitting(true);
    try {
      const { id: _id, ...data } = preview;
      const adminEmail = form.adminEmail.trim().toLowerCase();
      const newInst = await api.registerInstitution({
        ...data,
        motto: `Est. ${data.established} — ${data.campus}, ${data.city}.`,
        adminName: form.adminName.trim(),
        adminEmail,
        adminPassword: form.adminPassword,
      });
      saveLastInstitution(newInst);
      // The administrator account exists now, so sign straight in to it
      const signedIn = await login({
        institutionId: newInst.id,
        email: adminEmail,
        password: form.adminPassword,
      });
      toast.success("Institution Registered!", {
        description: signedIn.ok
          ? `${newInst.name} is ready. You are signed in as its administrator.`
          : `${newInst.name} is ready. Sign in with ${adminEmail}.`,
      });
      if (!signedIn.ok) onSuccess(newInst, adminEmail);
    } catch (err) {
      toast.error("Registration failed", { description: apiErrorMessage(err) });
    } finally {
      setIsSubmitting(false);
    }
  };

  return (
    <div className="animate-in fade-in slide-in-from-right-4 duration-300">
      {/* Header */}
      <div className="mb-6 flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
        <div className="text-left">
          <button
            type="button"
            onClick={onCancel}
            className="group mb-4 inline-flex items-center gap-1.5 rounded-lg px-1 py-0.5 text-xs font-medium text-muted-foreground transition-colors hover:text-foreground cursor-pointer"
          >
            <ArrowLeft className="h-3.5 w-3.5 transition-transform group-hover:-translate-x-0.5" />
            Back to sign in
          </button>
          <p className="flex items-center gap-2 text-[11px] font-semibold uppercase tracking-[0.2em] text-[#1E447A] dark:text-[#9BB8E8]">
            <span
              aria-hidden="true"
              className="h-px w-5 bg-[#B89B63]/70 dark:bg-[#C9AD74]/70"
            />
            Self-service onboarding
          </p>
          <h1 className="login-font-serif mt-2 text-3xl sm:text-[2.25rem] font-normal tracking-[-0.02em] text-foreground leading-[1.1]">
            Register your institution
          </h1>
          <p className="mt-1.5 max-w-lg text-sm text-muted-foreground">
            Set up your campus workspace, domain access, and administrative
            credentials in minutes.
          </p>
        </div>

        <div
          aria-hidden="true"
          className="hidden shrink-0 items-center gap-3 rounded-2xl border border-slate-900/[0.08] bg-card/90 px-3.5 py-2.5 shadow-[0_10px_30px_-15px_rgba(15,23,42,0.16)] backdrop-blur-md sm:flex dark:border-white/[0.1]"
        >
          <InstitutionAvatar institution={preview} size="sm" />
          <div className="min-w-0 max-w-[165px]">
            <p className="truncate text-xs font-semibold text-foreground">
              {preview.shortName}
            </p>
            <p className="login-font-mono truncate text-[10px] text-muted-foreground">
              {preview.code} · {preview.domain}
            </p>
          </div>
        </div>
      </div>

      <form onSubmit={handleSubmit} noValidate className="space-y-4">
        {/* Campus Details */}
        <section className="rounded-[22px] border border-slate-900/[0.08] bg-card/95 p-5 shadow-[0_14px_40px_-24px_rgba(15,23,42,0.16),0_2px_8px_-2px_rgba(15,23,42,0.04)] backdrop-blur-xl sm:p-6 dark:border-white/[0.09]">
          <SectionHeading
            icon={Building2}
            title="Campus Details"
            hint="How your institution appears across the platform"
          />
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
            <Field
              id="reg-name"
              label="Institution Full Name"
              placeholder="e.g. Horizon Institute of Technology"
              value={form.name}
              onChange={(e) => handleNameChange(e.target.value)}
              className="sm:col-span-2"
              autoFocus
            />
            <Field
              id="reg-short"
              label="Short Display Name"
              placeholder="e.g. Horizon"
              value={form.shortName}
              onChange={(e) => update("shortName", e.target.value)}
              maxLength={24}
            />
            <Field
              id="reg-campus"
              label="Campus / Branch"
              placeholder="e.g. Main Campus"
              value={form.campus}
              onChange={(e) => update("campus", e.target.value)}
            />
            <Field
              id="reg-city"
              label="City"
              placeholder="e.g. Bengaluru"
              value={form.city}
              onChange={(e) => update("city", e.target.value)}
              className="sm:col-span-2"
            />
          </div>
          <div className="mt-4 space-y-2">
            <span className="text-[12px] font-semibold tracking-[0.01em] text-foreground/90">
              Institution Type
            </span>
            <div
              role="radiogroup"
              aria-label="Institution type"
              className="grid grid-cols-2 sm:grid-cols-4 gap-2"
            >
              {INSTITUTION_TYPES.map((type) => {
                const active = form.type === type;
                return (
                  <button
                    key={type}
                    type="button"
                    role="radio"
                    aria-checked={active}
                    onClick={() => update("type", type)}
                    className={`h-10 rounded-xl border px-2 text-xs font-semibold transition-all duration-150 cursor-pointer focus-visible:outline-none focus-visible:ring-4 focus-visible:ring-[#1E447A]/15 ${
                      active
                        ? "border-[#1E447A] bg-[#162749] text-white shadow-[0_6px_16px_-6px_rgba(22,39,73,0.45)] dark:border-[#9BB8E8] dark:bg-[#E7EEF9] dark:text-[#0D1A33]"
                        : "border-slate-900/[0.1] bg-[#F8FAFD] text-muted-foreground hover:border-[#1E447A]/35 hover:text-foreground dark:border-white/[0.1] dark:bg-white/[0.03]"
                    }`}
                  >
                    {type}
                  </button>
                );
              })}
            </div>
          </div>
        </section>

        {/* Access & Domain */}
        <section className="rounded-[22px] border border-slate-900/[0.08] bg-card/95 p-5 shadow-[0_14px_40px_-24px_rgba(15,23,42,0.16),0_2px_8px_-2px_rgba(15,23,42,0.04)] backdrop-blur-xl sm:p-6 dark:border-white/[0.09]">
          <SectionHeading
            icon={ShieldCheck}
            title="Access & Domain"
            hint="Used for code lookup and institutional email sign-in"
          />
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-3.5">
            <Field
              id="reg-code"
              label="Campus Code"
              placeholder="e.g. HIT-01"
              value={form.code}
              onChange={(e) => {
                setCodeEdited(true);
                update("code", e.target.value.toUpperCase());
              }}
              maxLength={12}
              autoComplete="off"
              className="[&_input]:login-font-mono"
            />
            <Field
              id="reg-domain"
              label="Official Domain"
              placeholder="e.g. horizon.edu"
              value={form.domain}
              onChange={(e) => update("domain", e.target.value)}
              inputMode="url"
              autoComplete="off"
              className="[&_input]:login-font-mono"
            />
            <Field
              id="reg-year"
              label="Founding Year"
              placeholder="e.g. 2015"
              value={form.established}
              onChange={(e) =>
                update("established", e.target.value.replace(/\D/g, ""))
              }
              inputMode="numeric"
              maxLength={4}
              className="[&_input]:login-font-mono"
            />
          </div>
        </section>

        {/* Initial Administrator */}
        <section className="rounded-[22px] border border-slate-900/[0.08] bg-card/95 p-5 shadow-[0_14px_40px_-24px_rgba(15,23,42,0.16),0_2px_8px_-2px_rgba(15,23,42,0.04)] backdrop-blur-xl sm:p-6 dark:border-white/[0.09]">
          <SectionHeading
            icon={UserCog}
            title="Initial Administrator"
            hint="The account that manages this portal; you can add staff later"
          />
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
            <Field
              id="reg-admin-name"
              label="Full Name"
              placeholder="e.g. Dr. Asha Menon"
              value={form.adminName}
              onChange={(e) => update("adminName", e.target.value)}
              autoComplete="name"
              maxLength={100}
            />
            <Field
              id="reg-admin-email"
              label="Email"
              type="email"
              placeholder="e.g. principal@horizon.edu"
              value={form.adminEmail}
              onChange={(e) => update("adminEmail", e.target.value)}
              autoComplete="email"
              maxLength={255}
            />
            <Field
              id="reg-admin-password"
              label={`Password (${MIN_PASSWORD_LENGTH}+ characters)`}
              type="password"
              value={form.adminPassword}
              onChange={(e) => update("adminPassword", e.target.value)}
              autoComplete="new-password"
              maxLength={128}
            />
            <Field
              id="reg-admin-password-confirm"
              label="Confirm Password"
              type="password"
              value={form.adminPasswordConfirm}
              onChange={(e) => update("adminPasswordConfirm", e.target.value)}
              autoComplete="new-password"
              maxLength={128}
            />
          </div>
        </section>

        {/* Actions */}
        <div className="flex flex-col-reverse sm:flex-row sm:items-center sm:justify-end gap-2.5 pt-2">
          <Button
            type="button"
            variant="ghost"
            onClick={onCancel}
            disabled={isSubmitting}
            className="h-12 rounded-xl px-5 text-sm font-medium cursor-pointer"
          >
            Cancel
          </Button>
          <Button
            type="submit"
            disabled={isSubmitting}
            className="group h-12 rounded-xl bg-gradient-to-b from-[#1A2E52] to-[#0D1A33] px-7 text-sm font-semibold text-white shadow-[inset_0_1px_0_rgba(255,255,255,0.18),0_12px_28px_-10px_rgba(13,26,51,0.52)] transition-all duration-150 hover:from-[#213A66] hover:to-[#122244] active:scale-[0.992] dark:from-[#F1F5FC] dark:to-[#DCE4F2] dark:text-[#0D1A33] dark:hover:from-white dark:hover:to-[#E4EBF6] cursor-pointer"
          >
            {isSubmitting ? (
              <>
                <Loader2 className="h-4 w-4 animate-spin" />
                Registering…
              </>
            ) : (
              <>
                Register &amp; Access Portal
                <ArrowRight className="h-4 w-4 transition-transform duration-150 group-hover:translate-x-0.5" />
              </>
            )}
          </Button>
        </div>
      </form>
    </div>
  );
});
