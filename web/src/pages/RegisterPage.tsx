import { isEmail, useForm } from '../lib/form';
import { Link } from '../router';
import { authApi } from '../api/auth';
import { signIn } from '../lib/session';
import { toast } from '../components/Toasts';
import { extractErrorMessage } from '../lib/api';
import { Input } from '../components/ui/Input';
import { Button } from '../components/ui/Button';
import { ThemeToggle } from '../components/ui/ThemeToggle';
import { LogoMark } from '../components/ui/Logo';

interface Values {
  first_name: string;
  last_name: string;
  email: string;
  password: string;
  confirm_password: string;
}

const check = (v: Values) => {
  const errors = {
    first_name: v.first_name ? undefined : 'First name is required',
    last_name: v.last_name ? undefined : 'Last name is required',
    email: isEmail(v.email) ? undefined : 'Invalid email address',
    password: v.password.length >= 8 ? undefined : 'Minimum 8 characters',
    confirm_password: v.confirm_password ? undefined : 'Please confirm your password',
  };
  // The last thing to look at, when everything else is right
  if (!Object.values(errors).some(Boolean) && v.password !== v.confirm_password) {
    errors.confirm_password = 'Passwords do not match';
  }
  return errors;
};

export function RegisterPage() {
  const form = useForm({} as Values, check);
  const { register, errors } = form;

  const onSubmit = form.submit(async ({ email, password, first_name, last_name }) => {
    try {
      await signIn(await authApi.register({ email, password, first_name, last_name }));
    } catch (err) {
      toast.error(extractErrorMessage(err));
    }
  });

  return (
    <div className="min-h-screen bg-slate-50 dark:bg-slate-950 flex items-center justify-center px-4 py-12 relative transition-theme">
      <div className="absolute top-1/3 left-1/2 -translate-x-1/2 -translate-y-1/2 h-[400px] w-[500px] bg-primary-600/8 dark:bg-primary-600/12 rounded-full blur-3xl pointer-events-none" />
      <div className="absolute top-4 right-4">
        <ThemeToggle className="text-slate-400 hover:text-slate-600 dark:hover:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800" />
      </div>

      <div className="relative w-full max-w-md animate-fade-up">
        <div className="text-center mb-8">
          <Link to="/" className="inline-flex items-center gap-2.5 mb-6 group">
            <LogoMark className="h-11 w-11 shrink-0 group-hover:scale-105 transition-transform duration-200" />
            <span className="font-bold text-slate-900 dark:text-white text-lg">PWB</span>
          </Link>
          <h1 className="text-2xl font-bold text-slate-900 dark:text-white">Create your account</h1>
          <p className="mt-2 text-sm text-slate-500 dark:text-slate-500">Start building your professional profile</p>
        </div>

        <div className="bg-white dark:bg-slate-900 rounded-2xl border border-slate-200/80 dark:border-slate-700/50 shadow-sm dark:shadow-card-dark p-8">
          <form onSubmit={onSubmit} className="space-y-5">
            <div className="grid grid-cols-2 gap-4">
              <Input label="First name" autoComplete="given-name" placeholder="Jane" error={errors.first_name} {...register('first_name')} />
              <Input label="Last name"  autoComplete="family-name" placeholder="Doe"  error={errors.last_name}  {...register('last_name')}  />
            </div>
            <Input label="Email" type="email" autoComplete="email" placeholder="you@example.com" error={errors.email} {...register('email')} />
            <Input label="Password" type="password" autoComplete="new-password" placeholder="••••••••" hint="Minimum 8 characters" error={errors.password} {...register('password')} />
            <Input label="Confirm password" type="password" autoComplete="new-password" placeholder="••••••••" error={errors.confirm_password} {...register('confirm_password')} />
            <Button type="submit" loading={form.submitting} className="w-full" size="lg">
              Create account
            </Button>
          </form>
        </div>

        <p className="mt-6 text-center text-sm text-slate-500 dark:text-slate-500">
          Already have an account?{' '}
          <Link to="/login" className="text-primary-500 hover:text-primary-400 font-medium transition-colors">
            Sign in
          </Link>
        </p>
      </div>
    </div>
  );
}
