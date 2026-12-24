import { api } from "../lib/api";
import type {
  AnalyticsData,
  PaginatedResponse,
  PWBUnit,
  PWBUnitCreatePayload,
  PWBUnitListItem,
  PWBUnitUpdatePayload,
} from "../types/api";

export const pwbUnitsApi = {
  list: () => api.get<PaginatedResponse<PWBUnitListItem>>("/pwbunits/", { params: { page: 1, page_size: 20 } }),
  get: (unitName: string) => api.get<PWBUnit>(`/pwbunits/${unitName}/`),
  create: (payload: PWBUnitCreatePayload) => api.post<PWBUnit>("/pwbunits/", payload),
  update: (unitName: string, payload: PWBUnitUpdatePayload) =>
    api.patch<PWBUnit>(`/pwbunits/${unitName}/`, payload),
  delete: (unitName: string) => api.delete(`/pwbunits/${unitName}/`),
  analytics: (unitName: string, period: number) =>
    api.get<AnalyticsData>(`/pwbunits/${unitName}/analytics/`, { params: { period } }),
};

export const unitsQuery = { queryKey: ["pwbunits"], queryFn: pwbUnitsApi.list };
export const unitQuery = (name: string) => ({
  queryKey: ["pwbunit", name],
  queryFn: () => pwbUnitsApi.get(name),
});
