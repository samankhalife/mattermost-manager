<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'; import Dialog from 'primevue/dialog'; import PrimeButton from 'primevue/button'; import MultiSelect from 'primevue/multiselect'; import ToggleSwitch from 'primevue/toggleswitch'; import DataTable from 'primevue/datatable'; import Column from 'primevue/column'; import InputText from 'primevue/inputtext'; import Select from 'primevue/select'; import Tag from 'primevue/tag'; import { apiFetch } from '../../api/client';
import { useOperationToast } from '../../composables/useOperationToast'; import Button from '../../components/Button.vue'; import Card from '../../components/Card.vue'; import EntityListFooter from '../../components/EntityListFooter.vue'; import Loading from '../../components/Loading.vue'; import ErrorState from '../../components/ErrorState.vue'; import { useAuthStore } from '../../auth/store';
type Role = { id: number; name: string; color?: string }; type Permission = { id: number; name: string; slug: string; description?: string }; type Candidate = { mattermost_user_id: string; username: string; email: string }; type Agent = { id: number; mattermost_user_id?: string; name: string; username?: string; email: string; status: 'active' | 'inactive'; is_super_admin: boolean; tags: Role[]; permissions: Permission[] }; type Meta = { page: number; per_page: number; count: number; total: number; total_pages: number; from: number; to: number; has_more: boolean };
const toast = useOperationToast();
const auth = useAuthStore(), items = ref<Agent[]>([]), roles = ref<Role[]>([]), permissions = ref<Permission[]>([]), candidates = ref<Candidate[]>([]), teams = ref<Array<{ id: number; display_name: string; name: string }>>([]), loading = ref(true), candidateLoading = ref(false), error = ref(''), notice = ref(''), search = ref(''), status = ref(''), roleFilter = ref(''), editing = ref<number | null>(null), modalOpen = ref(false), saving = ref(false), passwordOpen = ref(false), passwordAgent = ref<Agent | null>(null), generatedPassword = ref(''), resettingPassword = ref(false), teamAssignOpen = ref(false), teamAssignAgent = ref<Agent | null>(null), assigningTeams = ref(false), page = ref(1), perPage = ref(25), meta = ref<Meta>({ page: 1, per_page: 25, count: 0, total: 0, total_pages: 0, from: 0, to: 0, has_more: false }), candidateSearch = ref(''), candidatePage = ref(1), candidateHasMore = ref(false); const form = reactive({ mattermost_user_id: '', status: 'active', is_super_admin: false, role_id: null as number | null, permission_ids: [] as number[] }); const teamAssignForm = reactive({ target_mode: 'selected', team_ids: [] as number[] }); const editingAgent = computed(() => items.value.find(item => item.id === editing.value)); let timer: ReturnType<typeof setTimeout> | undefined, sequence = 0;
async function load() { const current = ++sequence; loading.value = true; try { const p = new URLSearchParams({ page: String(page.value), per_page: String(perPage.value) }); if (search.value.trim()) p.set('search', search.value.trim()); if (status.value) p.set('status', status.value); if (roleFilter.value) p.set('role_id', roleFilter.value); const requests: Promise<unknown>[] = [apiFetch<{ data: Agent[]; meta: Meta }>(`/api/v1/agents-managed?${p}`), apiFetch<{ data: Role[] }>('/api/v1/tags-managed')]; if (auth.user?.is_super_admin) requests.push(apiFetch<{ data: Permission[] }>('/api/v1/permissions-managed')); const [a, b, c] = await Promise.all(requests) as [{ data: Agent[]; meta: Meta }, { data: Role[] }, { data: Permission[] } | undefined]; if (current !== sequence) return; items.value = a.data ?? []; meta.value = a.meta; roles.value = b.data ?? []; permissions.value = c?.data ?? []; error.value = '' } catch (e) { if (current === sequence) error.value = e instanceof Error ? e.message : 'Agents unavailable' } finally { if (current === sequence) loading.value = false } }
async function loadCandidates(reset = false) { if (reset) candidatePage.value = 1; candidateLoading.value = true; try { const p = new URLSearchParams({ page: String(candidatePage.value), per_page: '50' }); if (candidateSearch.value.trim()) p.set('search', candidateSearch.value.trim()); const r = await apiFetch<{ data: Candidate[]; meta: { has_more: boolean } }>(`/api/v1/agent-candidates?${p}`); candidates.value = r.data ?? []; candidateHasMore.value = r.meta?.has_more ?? false } catch (e) { error.value = e instanceof Error ? e.message : 'Mattermost users unavailable' } finally { candidateLoading.value = false } }
function reset() { editing.value = null; Object.assign(form, { mattermost_user_id: '', status: 'active', is_super_admin: false, role_id: null, permission_ids: [] }); candidates.value = [] } function close(force = false) { if (force || !saving.value) { modalOpen.value = false; reset() } } async function create() { reset(); modalOpen.value = true; await loadCandidates(true) } function edit(i: Agent) { editing.value = i.id; Object.assign(form, { mattermost_user_id: i.mattermost_user_id ?? '', status: i.status, is_super_admin: i.is_super_admin, role_id: i.tags?.[0]?.id ?? null, permission_ids: (i.permissions ?? []).map(x => x.id) }); modalOpen.value = true }
async function save() { saving.value = true; error.value = ''; try { const mode = editing.value !== null; await apiFetch(mode ? `/api/v1/agents/${editing.value}` : '/api/v1/agents', { method: mode ? 'PATCH' : 'POST', body: JSON.stringify({ mattermost_user_id: mode ? undefined : form.mattermost_user_id, status: form.status, role_id: form.role_id, permission_ids: form.permission_ids, is_super_admin: form.is_super_admin }) }); toast.success(mode ? 'Agent updated.' : 'Agent created.'); close(true); await load() } catch (e) { toast.error(e instanceof Error ? e.message : 'Unable to save agent') } finally { saving.value = false } } async function resetPassword(i: Agent) { passwordAgent.value = i; generatedPassword.value = ''; passwordOpen.value = true } async function generatePassword() { if (!passwordAgent.value) return; resettingPassword.value = true; try { const r = await apiFetch<{ data: { password: string } }>(`/api/v1/agents/${passwordAgent.value.id}/reset-password`, { method: 'POST', body: JSON.stringify({}) }); generatedPassword.value = r.data.password; toast.success('Password reset. Copy and share it securely.') } catch (e) { toast.error(e instanceof Error ? e.message : 'Unable to reset password') } finally { resettingPassword.value = false } } async function copyPassword() { if (generatedPassword.value) { await navigator.clipboard.writeText(generatedPassword.value); toast.info('Password copied to clipboard.') } } async function openTeamAssign(i: Agent) { teamAssignAgent.value = i; teamAssignForm.target_mode = 'selected'; teamAssignForm.team_ids = []; teamAssignOpen.value = true; if (!teams.value.length) { try { teams.value = (await apiFetch<{ data: Array<{ id: number; display_name: string; name: string }> }>('/api/v1/teams?page=1&per_page=200')).data ?? [] } catch (e) { toast.error(e instanceof Error ? e.message : 'Teams unavailable') } } } async function assignTeams() { if (!teamAssignAgent.value) return; assigningTeams.value = true; try { const response = await apiFetch<{ data: { added: number; skipped: number; failed: number } }>(`/api/v1/agents/${teamAssignAgent.value.id}/teams`, { method: 'POST', body: JSON.stringify(teamAssignForm) }); toast.success(`Added to ${response.data.added} teams${response.data.skipped ? `; ${response.data.skipped} already assigned` : ''}${response.data.failed ? `; ${response.data.failed} failed` : ''}.`); teamAssignOpen.value = false } catch (e) { toast.error(e instanceof Error ? e.message : 'Unable to assign teams') } finally { assigningTeams.value = false } } async function removeAgent(i: Agent) { if (!confirm('Delete this agent from Manager? The Mattermost user will remain active.')) return; try { await apiFetch(`/api/v1/agents/${i.id}`, { method: 'DELETE' }); toast.success('Agent deleted.'); await load() } catch (e) { toast.error(e instanceof Error ? e.message : 'Unable to delete agent') } } async function setStatus(i: Agent, value: 'active' | 'inactive') { try { await apiFetch(`/api/v1/agents/${i.id}/status`, { method: 'PATCH', body: JSON.stringify({ status: value }) }); toast.success(value === 'active' ? 'Agent activated.' : 'Agent deactivated.'); await load() } catch (e) { toast.error(e instanceof Error ? e.message : 'Unable to update status') } }
function resetLoad() { page.value = 1; void load() } function changePage(v: number) { page.value = v; void load() } function changePerPage(v: number) { perPage.value = v; resetLoad() } watch([status, roleFilter], resetLoad); watch(search, () => { if (timer) clearTimeout(timer); timer = setTimeout(resetLoad, 300) }); onMounted(load);
</script>
<template>
    <section>
        <div class="entity-page-header">
            <div class="page-heading">
                <p class="eyebrow">Management</p>
                <h1>Agents</h1>
            </div>
            <PrimeButton label="Add agent" severity="success" @click="create" />
        </div>
        <Card class="customers-card">
            <div class="customers-toolbar channels-toolbar agents-toolbar">
                <div class="agents-search-field"><span class="pi pi-search" aria-hidden="true" />
                    <InputText v-model="search" class="customers-search-input" placeholder="Search agents"
                        aria-label="Search agents" />
                </div><Select v-model="status" class="agents-filter"
                    :options="[{ label: 'All statuses', value: '' }, { label: 'Active', value: 'active' }, { label: 'Inactive', value: 'inactive' }]"
                    option-label="label" option-value="value" placeholder="Status" aria-label="Status filter" /><Select
                    v-model="roleFilter" class="agents-filter" :options="roles" option-label="name" option-value="id"
                    placeholder="Role" show-clear aria-label="Role filter" />
            </div>
            <p v-if="notice" class="form-notice">{{ notice }}</p>
            <Loading v-if="loading && !items.length" />
            <ErrorState v-else-if="error && !items.length" :message="error" @retry="load" /><template v-else>
                <p v-if="error" class="form-error customers-inline-error">{{ error }}</p>
                <DataTable :value="items" data-key="id" class="customers-table" striped-rows :loading="loading"
                    empty-message="No agents found.">
                    <Column header="Username"><template #body="{ data }">{{ data.username || data.name }}</template>
                    </Column>
                    <Column field="email" header="Email" />
                    <Column header="Roles"><template #body="{ data }">
                            <div class="agent-tags">
                                <Tag v-for="r in data.tags" :key="r.id" :value="r.name" severity="secondary" />
                            </div>
                        </template>
                    </Column>
                    <Column header="Permissions" class="agent-permissions-column"><template #body="{ data }">
                            <div class="agent-permissions-cell"
                                :title="data.permissions.map((permission: Permission) => permission.name).join(', ')">
                                <span v-for="permission in data.permissions.slice(0, 3)" :key="permission.id"
                                    class="tag-chip">{{ permission.name }}</span>
                                <Tag v-if="data.permissions.length > 3" :value="`+${data.permissions.length - 3}`"
                                    severity="secondary" /><span v-if="!data.permissions.length" class="muted">—</span>
                            </div>
                        </template>
                    </Column>
                    <Column header="Access"><template #body="{ data }">
                            <Tag :value="data.is_super_admin ? 'Super Admin' : 'Agent'"
                                :severity="data.is_super_admin ? 'success' : 'info'" />
                        </template></Column>
                    <Column header="Status"><template #body="{ data }">
                            <Tag :value="data.status" :severity="data.status === 'active' ? 'success' : 'danger'" />
                        </template>
                    </Column>
                    <Column header="Actions"><template #body="{ data }">
                            <div class="row-actions">
                                <PrimeButton label="Edit" severity="secondary" outlined size="small"
                                    @click="edit(data)" />
                                <PrimeButton label="Assign teams" severity="secondary" outlined size="small"
                                    @click="openTeamAssign(data)" />
                                <PrimeButton label="Reset password" severity="warn" outlined size="small"
                                    @click="resetPassword(data)" />
                                <PrimeButton v-if="data.status === 'active'" label="Deactivate" severity="secondary"
                                    outlined size="small" @click="setStatus(data, 'inactive')" />
                                <PrimeButton v-else label="Activate" severity="success" outlined size="small"
                                    @click="setStatus(data, 'active')" />
                                <PrimeButton v-if="String(data.id) !== String(auth.user?.id)" label="Delete"
                                    severity="danger" outlined size="small" @click="removeAgent(data)" />
                            </div>
                        </template>
                    </Column>
                </DataTable>
                <EntityListFooter :page="page" :per-page="perPage" :total="meta.total" :total-pages="meta.total_pages"
                    :from="meta.from" :to="meta.to" :loading="loading" @page="changePage" @per-page="changePerPage" />
            </template>
        </Card>
        <Dialog v-model:visible="modalOpen" modal :header="editing ? 'Edit agent' : 'Add agent'"
            :style="{ width: 'min(720px,calc(100vw - 32px))' }" :closable="!saving" @hide="reset">
            <form class="role-form" @submit.prevent="save"><template v-if="!editing"><label class="field"><span>Find
                            Mattermost user</span>
                        <div class="form-actions">
                            <InputText v-model="candidateSearch" fluid placeholder="Username or email" />
                            <PrimeButton type="button" label="Search" severity="secondary" outlined
                                :loading="candidateLoading" @click="loadCandidates(true)" />
                        </div>
                    </label><label class="field"><span>Mattermost user</span><Select v-model="form.mattermost_user_id"
                            :options="candidates" option-label="username" option-value="mattermost_user_id" filter
                            placeholder="Select a Mattermost user" required fluid><template #option="{ option }">
                                <div class="role-permission-option">
                                    <strong>{{ option.username }}</strong><small>{{ option.email }}</small>
                                </div>
                            </template></Select></label></template><template v-else><label
                        class="field"><span>Username</span>
                        <InputText :model-value="editingAgent?.username || editingAgent?.name" disabled fluid />
                    </label><label class="field"><span>Email</span>
                        <InputText :model-value="editingAgent?.email" disabled fluid />
                    </label></template><label class="field"><span>Role</span><Select v-model="form.role_id"
                        :options="roles" option-label="name" option-value="id" placeholder="Select role" required
                        fluid /></label><label class="field"><span>Status</span><Select v-model="form.status"
                        :options="[{ label: 'Active', value: 'active' }, { label: 'Inactive', value: 'inactive' }]"
                        option-label="label" option-value="value" fluid /></label><label
                    v-if="auth.user?.is_super_admin" class="field agent-permissions-field"><span>Direct
                        permissions</span>
                    <MultiSelect v-model="form.permission_ids" :options="permissions" option-label="name"
                        option-value="id" display="chip" filter fluid class="agent-permissions-select"
                        placeholder="Select direct permissions"><template #option="{ option }">
                            <div class="role-permission-option">
                                <strong>{{ option.name }}</strong>
                                <code>{{ option.slug }}</code>
                                <small v-if="option.description">{{ option.description }}</small>
                            </div>
                        </template></MultiSelect>
                </label><label v-if="auth.user?.is_super_admin" class="switch-row">
                    <ToggleSwitch v-model="form.is_super_admin" /> Super Admin
                </label>
                <p v-if="error" class="form-error">{{ error }}</p>
                <div class="form-actions">
                    <PrimeButton type="button" label="Cancel" severity="secondary" outlined :disabled="saving"
                        @click="close()" />
                    <PrimeButton type="submit" label="Save agent" :loading="saving" />
                </div>
            </form>
        </Dialog>
        <Dialog v-model:visible="teamAssignOpen" modal header="Assign agent to teams"
            :style="{ width: 'min(620px,calc(100vw - 32px))' }">
            <form class="role-form" @submit.prevent="assignTeams"><label class="field"><span>Target</span><Select
                        v-model="teamAssignForm.target_mode"
                        :options="[{ label: 'Selected teams', value: 'selected' }, { label: 'All active teams', value: 'all_active' }]"
                        option-label="label" option-value="value" fluid /></label><label
                    v-if="teamAssignForm.target_mode === 'selected'" class="field"><span>Teams</span>
                    <MultiSelect v-model="teamAssignForm.team_ids" :options="teams" option-label="display_name"
                        option-value="id" display="chip" filter show-toggle-all fluid placeholder="Select teams" />
                </label>
                <div class="form-actions">
                    <PrimeButton type="button" label="Cancel" severity="secondary" outlined :disabled="assigningTeams"
                        @click="teamAssignOpen = false" />
                    <PrimeButton type="submit" label="Add to teams" :loading="assigningTeams"
                        :disabled="teamAssignForm.target_mode === 'selected' && !teamAssignForm.team_ids.length" />
                </div>
            </form>
        </Dialog>
        <Dialog v-model:visible="passwordOpen" modal header="Reset Manager password"
            :style="{ width: 'min(540px,calc(100vw - 32px))' }">
            <div class="role-form">
                <p>Generate a new local Mattermost Manager password for <strong>{{ passwordAgent?.name }}</strong>.</p>
                <div v-if="generatedPassword" class="generated-password"><code>{{ generatedPassword }}</code>
                    <PrimeButton label="Copy" icon="pi pi-copy" severity="secondary" outlined @click="copyPassword" />
                </div>
                <p v-else class="muted">The password is displayed once. Share it securely with the Agent.</p>
                <div class="form-actions">
                    <PrimeButton label="Cancel" severity="secondary" outlined @click="passwordOpen = false" />
                    <PrimeButton label="Generate password" severity="warning" :loading="resettingPassword"
                        @click="generatePassword" />
                </div>
            </div>
        </Dialog>
    </section>
</template>
