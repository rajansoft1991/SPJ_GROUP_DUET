import { Building2, ShieldCheck, Waypoints } from "lucide-react";
import { Logo } from "@/components/shell/logo";
import { AuthThemeToggle } from "@/components/ui/theme-switch";

const points = [
  { icon: Building2, title: "Every company, one sign-in", text: "Move between the companies and branches you work in without signing in again." },
  { icon: ShieldCheck, title: "Access by role", text: "What you see and can do is set per company, module and action by your administrator." },
  { icon: Waypoints, title: "Built for the whole group", text: "Group, business category, sub-category and type of business, down to each branch." },
];

export default function AuthLayout({ children }: LayoutProps<"/">) {
  return (
    <div className="grid min-h-screen lg:grid-cols-[minmax(0,1.05fr)_minmax(0,1fr)]">
      <aside className="relative hidden overflow-hidden bg-primary text-primary-foreground lg:flex lg:flex-col">
        <div
          aria-hidden
          className="absolute inset-0 opacity-[0.14]"
          style={{
            backgroundImage:
              "radial-gradient(circle at 20% 10%, white 0, transparent 35%), radial-gradient(circle at 90% 80%, white 0, transparent 30%), linear-gradient(white 1px, transparent 1px), linear-gradient(90deg, white 1px, transparent 1px)",
            backgroundSize: "auto, auto, 44px 44px, 44px 44px",
          }}
        />
        <div aria-hidden className="absolute inset-0 bg-gradient-to-br from-black/0 via-black/5 to-black/25" />
        <div className="relative flex flex-1 flex-col justify-between p-12 xl:p-16">
          <div className="flex items-center gap-2.5 [&_.bg-primary]:bg-white/15 [&_.text-muted-foreground]:text-primary-foreground/70">
            <Logo />
          </div>
          <div className="max-w-lg space-y-10">
            <div className="space-y-4">
              <h1 className="text-4xl font-semibold leading-tight tracking-tight xl:text-[2.75rem]">
                Run every SPJ GROUP company from one place.
              </h1>
              <p className="text-base text-primary-foreground/80">
                Sales, purchase, inventory, finance and people, with access controlled for each company you work in.
              </p>
            </div>
            <ul className="space-y-5">
              {points.map(({ icon: Icon, title, text }) => (
                <li key={title} className="flex gap-4">
                  <span className="flex size-10 shrink-0 items-center justify-center rounded-lg bg-white/12 ring-1 ring-white/20">
                    <Icon className="size-5" />
                  </span>
                  <span>
                    <span className="block font-medium">{title}</span>
                    <span className="block text-sm text-primary-foreground/75">{text}</span>
                  </span>
                </li>
              ))}
            </ul>
          </div>
          <p className="text-sm text-primary-foreground/60">© SPJ GROUP (Santan Parwati) · For authorised users only</p>
        </div>
      </aside>

      <main className="relative flex flex-col">
        <div className="flex items-center justify-between p-5 lg:justify-end">
          <div className="lg:hidden">
            <Logo />
          </div>
          <AuthThemeToggle />
        </div>
        <div className="flex flex-1 items-center justify-center px-5 pb-16 sm:px-8">
          <div className="w-full max-w-[25rem]">{children}</div>
        </div>
      </main>
    </div>
  );
}
