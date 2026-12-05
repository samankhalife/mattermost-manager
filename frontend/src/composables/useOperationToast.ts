import { useToast } from "primevue/usetoast";

export function useOperationToast() {
  const toast = useToast();
  function success(detail: string, summary = "Success") {
    toast.add({ severity: "success", summary, detail, life: 3200 });
  }
  function info(detail: string, summary = "Information") {
    toast.add({ severity: "info", summary, detail, life: 3200 });
  }
  function warn(detail: string, summary = "Attention") {
    toast.add({ severity: "warn", summary, detail, life: 5000 });
  }
  function error(detail: string, summary = "Operation failed") {
    toast.add({ severity: "error", summary, detail, life: 6000 });
  }
  return { success, info, warn, error };
}
