// The host's look, reproduced with its own utility classes: a plugin frontend
// is a separate build with no access to the host's components.

export function Btn({
  variant = "default",
  ...props
}: React.ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: "default" | "outline";
}) {
  return (
    <button
      type="button"
      className={`${buttonBase} ${
        variant === "outline" ? buttonOutline : buttonDefault
      }`}
      {...props}
    />
  );
}

const buttonBase =
  "inline-flex h-8 items-center justify-center gap-1.5 rounded-md px-3 text-xs font-medium transition-colors disabled:pointer-events-none disabled:opacity-50";
const buttonDefault =
  "bg-primary text-primary-foreground hover:bg-primary/90";
const buttonOutline = "border border-input bg-background hover:bg-accent";

export const linkButtonClass = `${buttonBase} ${buttonDefault}`;

export function ErrorText({ children }: { children: React.ReactNode }) {
  return (
    <p role="alert" className="text-sm text-destructive">
      {children}
    </p>
  );
}
