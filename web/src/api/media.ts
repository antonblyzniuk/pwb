import { api } from "../lib/api";
import type { Photo } from "../types/api";

const upload = <T,>(path: string, field: string, file: File, more: Record<string, string> = {}) => {
  const form = new FormData();
  form.append(field, file);
  for (const name in more) form.append(name, more[name]);
  return api.post<T>(path, form);
};

/** The pictures of the projects or the certifications of a unit, one for each row. */
const rowImage = (rows: "portfolio-items" | "certifications") => ({
  upload: (unitName: string, id: number, file: File) =>
    upload<{ image: string }>(`/pwbunits/${unitName}/${rows}/${id}/image/`, "image", file),
  delete: (unitName: string, id: number) => api.delete(`/pwbunits/${unitName}/${rows}/${id}/image/`),
});
const portfolio = rowImage("portfolio-items");
const certification = rowImage("certifications");

export const mediaApi = {
  listPhotos: (unitName: string) => api.get<Photo[]>(`/pwbunits/${unitName}/photos/`),
  uploadPhoto: (unitName: string, file: File, isMain = false) =>
    upload<Photo>(`/pwbunits/${unitName}/photos/`, "image", file, { is_main: String(isMain) }),
  setMainPhoto: (unitName: string, id: number) =>
    api.patch<Photo>(`/pwbunits/${unitName}/photos/${id}/`, { is_main: "true" }),
  deletePhoto: (unitName: string, id: number) => api.delete(`/pwbunits/${unitName}/photos/${id}/`),

  uploadPdfResume: (unitName: string, file: File) =>
    upload<{ pdf_resume: string }>(`/pwbunits/${unitName}/pdf-resume/`, "file", file),
  deletePdfResume: (unitName: string) => api.delete(`/pwbunits/${unitName}/pdf-resume/`),

  uploadPortfolioImage: portfolio.upload,
  deletePortfolioImage: portfolio.delete,
  uploadCertificationImage: certification.upload,
  deleteCertificationImage: certification.delete,
};
