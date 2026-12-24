import { navigate } from '../router';
import { queries, useMutation, useQuery } from '../lib/query';
import { ArrowLeft } from '../components/Icons';
import { pwbUnitsApi, unitQuery, unitsQuery } from '../api/pwbunits';
import { toast } from '../components/Toasts';
import { extractErrorMessage } from '../lib/api';
import { DashboardLayout } from '../components/layout/DashboardLayout';
import { PWBUnitForm } from '../components/pwbunit/PWBUnitForm';
import { PageSpinner } from '../components/ui/Spinner';
import type { PWBUnitUpdatePayload } from '../types/api';

export function PWBUnitEditPage({ unit_name }: { unit_name: string }) {
  const { data: unit, isLoading, isError } = useQuery(unitQuery(unit_name));

  const save = useMutation({
    mutationFn: (payload: PWBUnitUpdatePayload) => pwbUnitsApi.update(unit_name, payload),
    onSuccess: (updated) => {
      queries.set(unitQuery(unit_name).queryKey, updated);
      void queries.invalidate(unitsQuery.queryKey);
      toast.success('Changes saved');
    },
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

        {isLoading && <PageSpinner />}

        {isError && (
          <div className="flex flex-col items-center justify-center py-24 text-center animate-scale-in">
            <p className="text-slate-500 dark:text-slate-500">PWBUnit not found or you don't have access.</p>
            <button onClick={() => navigate('/dashboard')} className="mt-4 text-sm text-primary-500 hover:underline">
              Go back
            </button>
          </div>
        )}

        {unit && (
          <PWBUnitForm
            unit={unit}
            onSave={save.mutate}
            saving={save.isPending}
          />
        )}
      </div>
    </DashboardLayout>
  );
}
