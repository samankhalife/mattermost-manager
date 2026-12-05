import { apiFetch } from '../api/client';
import type { ExternalIncident, IncidentPublication, IncidentSource, IncidentSyncResult, IncidentUpdate } from './types';
const base='/api/v1/incidents';
export const incidentsApi={
 sources:()=>apiFetch<{data:IncidentSource[]}>(`${base}/sources`),
 createSource:(body:unknown)=>apiFetch<IncidentSource>(`${base}/sources`,{method:'POST',body:JSON.stringify(body)}),
 updateSource:(id:number,body:unknown)=>apiFetch<IncidentSource>(`${base}/sources/${id}`,{method:'PATCH',body:JSON.stringify(body)}),
 syncSource:(id:number)=>apiFetch<IncidentSyncResult>(`${base}/sources/${id}/sync`,{method:'POST'}),
 list:()=>apiFetch<{data:ExternalIncident[]}>(base),
 detail:(id:number)=>apiFetch<ExternalIncident>(`${base}/${id}`),
 updates:(id:number)=>apiFetch<{data:IncidentUpdate[]}>(`${base}/${id}/updates`),
 publication:(id:number)=>apiFetch<{data:IncidentPublication|null}>(`${base}/${id}/publication`),
 publish:(id:number,body:unknown)=>apiFetch<{data:IncidentPublication}>(`${base}/${id}/broadcast`,{method:'POST',body:JSON.stringify(body)}),
 publishUpdate:(id:number,body:unknown)=>apiFetch<{data:IncidentPublication}>(`${base}/${id}/broadcast-updates`,{method:'POST',body:JSON.stringify(body)}),
 publishCustomUpdate:(id:number,body:unknown)=>apiFetch<{data:IncidentPublication}>(`${base}/${id}/broadcast-custom-updates`,{method:'POST',body:JSON.stringify(body)}),
};
