import { atMost, isEmail, useForm } from '../lib/form';
import { navigate, Link } from '../router';
import { useMutation } from '../lib/query';
import { ArrowLeft, FileJson } from '../components/Icons';
import { pwbUnitsApi } from '../api/pwbunits';
import { toast } from '../components/Toasts';
import { extractErrorMessage } from '../lib/api';
import { DashboardLayout } from '../components/layout/DashboardLayout';
import { Input } from '../components/ui/Input';
import { Textarea } from '../components/ui/Textarea';
import { Button } from '../components/ui/Button';
import { Card, CardHeader, CardTitle } from '../components/ui/Card';

interface Values {
  unit_name: string;
  first_name: string;
  last_name: string;
  headline: string;
  email: string;
  phone: string;
  location: string;
  about: string;
}

const required = (text: string) => (text ? undefined : 'Required');
const check = (v: Values) => ({
  unit_name:
    required(v.unit_name) ??
    (!/^[a-z0-9-]+$/.test(v.unit_name)
      ? 'Lowercase letters, numbers and hyphens only'
      : v.unit_name.length > 80
        ? atMost(80)
        : undefined),
  first_name: required(v.first_name),
  last_name: required(v.last_name),
  headline: required(v.headline) ?? (v.headline.length > 120 ? atMost(120) : undefined),
  email: isEmail(v.email) ? undefined : 'Invalid email',
});

export function PWBUnitCreatePage() {
  const { register, submit, errors } = useForm({} as Values, check);

  const create = useMutation({
    mutationFn: pwbUnitsApi.create,
    onSuccess: (unit) => { toast.success('PWBUnit created'); navigate(`/dashboard/pwbunits/${unit.unit_name}/edit`); },
    onError: (err) => toast.error(extractErrorMessage(err)),
  });

  return (
    <DashboardLayout>
      <div className="page-enter">
        <button
          onClick={() => navigate('/dashboard')}
          className="inline-flex items-center gap-2 text-sm text-slate-500 dark:text-slate-500 hover:text-slate-700 dark:hover:text-slate-300 mb-6 transition-colors group"
        >
          <ArrowLeft className="h-4 w-4 group-hover:-translate-x-0.5 transition-transform duration-150" />
          Back to dashboard
        </button>
        <div className="flex items-start justify-between gap-4 mb-1">
          <h1 className="text-2xl font-bold text-slate-900 dark:text-white">Create PWBUnit</h1>
          <Link
            to="/dashboard/pwbunits/import"
            className="inline-flex items-center gap-2 px-4 py-2 text-sm font-medium rounded-lg border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 text-slate-700 dark:text-slate-300 hover:bg-slate-50 dark:hover:bg-slate-800 hover:border-primary-400 dark:hover:border-primary-600 transition-all duration-150 shrink-0"
          >
            <FileJson className="h-4 w-4 text-primary-500" />
            Import from JSON
          </Link>
        </div>
        <p className="text-sm text-slate-500 dark:text-slate-500 mb-8">Start with the basics — add more sections after creation.</p>

        <Card className="max-w-2xl">
          <CardHeader><CardTitle>Basic information</CardTitle></CardHeader>
          <form onSubmit={submit((d) => void create.mutate(d))} className="space-y-5">
            <Input
              label="Unit name (slug)"
              placeholder="jane-doe"
              hint="Becomes the URL identifier — lowercase letters, numbers and hyphens, globally unique"
              error={errors.unit_name}
              {...register('unit_name')}
            />
            <div className="grid grid-cols-2 gap-4">
              <Input label="First name" placeholder="Jane" error={errors.first_name} {...register('first_name')} />
              <Input label="Last name"  placeholder="Doe"  error={errors.last_name}  {...register('last_name')}  />
            </div>
            <Input label="Headline" placeholder="Senior Software Engineer" hint="Max 120 characters" error={errors.headline} {...register('headline')} />
            <Input label="Contact email" type="email" placeholder="jane@example.com" error={errors.email} {...register('email')} />
            <div className="grid grid-cols-2 gap-4">
              <Input label="Phone (optional)"    placeholder="+1 234 567 8900" {...register('phone')}    />
              <Input label="Location (optional)" placeholder="New York, NY"    {...register('location')} />
            </div>
            <Textarea label="About (optional)" placeholder="A short bio about yourself..." rows={4} {...register('about')} />
            <div className="flex gap-3 justify-end pt-2">
              <Button variant="secondary" type="button" onClick={() => navigate('/dashboard')}>Cancel</Button>
              <Button type="submit" loading={create.isPending}>Create &amp; continue editing</Button>
            </div>
          </form>
        </Card>
      </div>
    </DashboardLayout>
  );
}
