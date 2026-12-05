<script setup lang="ts">
import { onMounted, reactive, ref, watch } from "vue";
import DataTable from "primevue/datatable";
import Column from "primevue/column";
import InputText from "primevue/inputtext";
import InputNumber from "primevue/inputnumber";
import Textarea from "primevue/textarea";
import ToggleSwitch from "primevue/toggleswitch";
import Dialog from "primevue/dialog";
import PrimeButton from "primevue/button";
import { apiFetch } from "../../api/client";
import { useOperationToast } from "../../composables/useOperationToast";
import Card from "../../components/Card.vue";
import EntityListFooter from "../../components/EntityListFooter.vue";
import Loading from "../../components/Loading.vue";
import ErrorState from "../../components/ErrorState.vue";
type Tag = {
  id: number;
  product_id: number;
  name: string;
  slug: string;
  is_active: boolean;
  sort_order: number;
};
type Product = {
  id: number;
  name: string;
  slug: string;
  description?: string;
  is_active: boolean;
  sort_order: number;
  tags: Tag[];
};
type Meta = {
  page: number;
  per_page: number;
  count: number;
  total: number;
  total_pages: number;
  from: number;
  to: number;
  has_more: boolean;
};
const toast = useOperationToast();
const products = ref<Product[]>([]),
  expanded = ref<Record<number, boolean>>({}),
  loading = ref(true),
  error = ref(""),
  notice = ref(""),
  search = ref(""),
  page = ref(1),
  perPage = ref(25),
  meta = ref<Meta>({
    page: 1,
    per_page: 25,
    count: 0,
    total: 0,
    total_pages: 0,
    from: 0,
    to: 0,
    has_more: false,
  }),
  productOpen = ref(false),
  tagOpen = ref(false),
  editingProduct = ref<number | null>(null),
  editingTag = ref<{ productId: number; tagId: number } | null>(null),
  saving = ref(false),
  tagSaving = ref(false);
const productForm = reactive({
  name: "",
  description: "",
  is_active: true,
  sort_order: 0,
});
const tagForm = reactive({
  product_id: 0,
  name: "",
  is_active: true,
  sort_order: 0,
});
let timer: ReturnType<typeof setTimeout> | undefined;
async function load() {
  loading.value = true;
  try {
    const p = new URLSearchParams({
      page: String(page.value),
      per_page: String(perPage.value),
    });
    if (search.value.trim()) p.set("search", search.value.trim());
    const r = await apiFetch<{ data: Product[]; meta: Meta }>(
      `/api/v1/products-managed?${p}`,
    );
    products.value = r.data ?? [];
    meta.value = r.meta;
    error.value = "";
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Products unavailable";
  } finally {
    loading.value = false;
  }
}
function changePage(v: number) {
  page.value = v;
  void load();
}
function changePerPage(v: number) {
  perPage.value = v;
  page.value = 1;
  void load();
}
function resetPage() {
  page.value = 1;
  void load();
}
watch(search, () => {
  if (timer) clearTimeout(timer);
  timer = setTimeout(resetPage, 300);
});
function toggle(id: number) {
  expanded.value = { ...expanded.value, [id]: !expanded.value[id] };
}
function resetProduct() {
  editingProduct.value = null;
  Object.assign(productForm, {
    name: "",
    description: "",
    is_active: true,
    sort_order: 0,
  });
}
function editProduct(p: Product) {
  editingProduct.value = p.id;
  Object.assign(productForm, {
    name: p.name,
    description: p.description ?? "",
    is_active: p.is_active,
    sort_order: p.sort_order,
  });
  productOpen.value = true;
}
function createProduct() {
  resetProduct();
  productOpen.value = true;
}
async function saveProduct() {
  saving.value = true;
  try {
    const mode = editingProduct.value !== null;
    await apiFetch(
      mode ? `/api/v1/products/${editingProduct.value}` : "/api/v1/products",
      { method: mode ? "PATCH" : "POST", body: JSON.stringify(productForm) },
    );
    productOpen.value = false;
    toast.success(mode ? "Product updated." : "Product created.");
    resetProduct();
    await load();
  } catch (e) {
    toast.error(e instanceof Error ? e.message : "Unable to save product");
  } finally {
    saving.value = false;
  }
}
async function toggleProduct(p: Product) {
  try {
    await apiFetch(`/api/v1/products/${p.id}`, {
      method: "PATCH",
      body: JSON.stringify({
        name: p.name,
        description: p.description ?? "",
        is_active: p.is_active,
        sort_order: p.sort_order,
      }),
    });
  } catch (e) {
    p.is_active = !p.is_active;
    error.value = e instanceof Error ? e.message : "Unable to update product";
  }
}
async function deleteProduct(p: Product) {
  if (confirm("Delete this product and all child tags?")) {
    await apiFetch(`/api/v1/products/${p.id}`, { method: "DELETE" });
    toast.success("Product deleted.");
    await load();
  }
}
function addTag(p: Product) {
  editingTag.value = null;
  Object.assign(tagForm, {
    product_id: p.id,
    name: "",
    is_active: true,
    sort_order: p.tags?.length ?? 0,
  });
  expanded.value = { ...expanded.value, [p.id]: true };
  tagOpen.value = true;
}
function editTag(t: Tag) {
  editingTag.value = { productId: t.product_id, tagId: t.id };
  Object.assign(tagForm, {
    product_id: t.product_id,
    name: t.name,
    is_active: t.is_active,
    sort_order: t.sort_order,
  });
  tagOpen.value = true;
}
async function saveTag() {
  tagSaving.value = true;
  try {
    const base = `/api/v1/products/${tagForm.product_id}/tags`;
    const mode = editingTag.value !== null;
    await apiFetch(mode ? `${base}/${editingTag.value!.tagId}` : base, {
      method: mode ? "PATCH" : "POST",
      body: JSON.stringify(tagForm),
    });
    tagOpen.value = false;
    toast.success(mode ? "Product tag updated." : "Product tag created.");
    editingTag.value = null;
    await load();
  } catch (e) {
    toast.error(e instanceof Error ? e.message : "Unable to save tag");
  } finally {
    tagSaving.value = false;
  }
}
async function toggleTag(t: Tag) {
  try {
    await apiFetch(`/api/v1/products/${t.product_id}/tags/${t.id}`, {
      method: "PATCH",
      body: JSON.stringify({
        name: t.name,
        is_active: t.is_active,
        sort_order: t.sort_order,
      }),
    });
  } catch (e) {
    t.is_active = !t.is_active;
    error.value = e instanceof Error ? e.message : "Unable to update tag";
  }
}
async function deleteTag(t: Tag) {
  if (confirm("Delete this product tag?")) {
    await apiFetch(`/api/v1/products/${t.product_id}/tags/${t.id}`, {
      method: "DELETE",
    });
    toast.success("Product tag deleted.");
    await load();
  }
}
onMounted(load);
</script>
<template>
  <section>
    <div class="entity-page-header">
      <div class="page-heading">
        <p class="eyebrow">Management</p>
        <h1>Products</h1>
      </div>
      <PrimeButton
        label="Create product"
        severity="success"
        @click="createProduct"
      />
    </div>
    <Card class="customers-card products-card">
      <div class="customers-toolbar">
        <span class="customers-search pi pi-search" />
        <InputText
          v-model="search"
          class="customers-search-input"
          placeholder="Search products or tags"
        />
      </div>
      <p v-if="notice" class="form-notice">{{ notice }}</p>
      <Loading v-if="loading && !products.length" />
      <ErrorState
        v-else-if="error && !products.length"
        :message="error"
        @retry="load"
      /><template v-else>
        <p v-if="error" class="form-error customers-inline-error">
          {{ error }}
        </p>
        <DataTable
          v-model:expanded-rows="expanded"
          :value="products"
          data-key="id"
          class="customers-table products-table"
          striped-rows
        >
          <Column expander style="width: 3rem" />
          <Column header="Product"
            ><template #body="{ data }"
              ><strong>{{ data.name }}</strong
              ><small class="muted">{{ data.slug }}</small></template
            >
          </Column>
          <Column header="Description"
            ><template #body="{ data }">{{
              data.description || "—"
            }}</template></Column
          >
          <Column header="Tags"
            ><template #body="{ data }">{{
              data.tags?.length ?? 0
            }}</template></Column
          >
          <Column field="sort_order" header="Order" />
          <Column header="Active"
            ><template #body="{ data }">
              <ToggleSwitch
                v-model="data.is_active"
                :aria-label="`Toggle ${data.name}`"
                @change="toggleProduct(data)"
              />
            </template>
          </Column>
          <Column header="Actions"
            ><template #body="{ data }">
              <div class="row-actions">
                <PrimeButton
                  label="Edit"
                  severity="secondary"
                  outlined
                  size="small"
                  @click="editProduct(data)"
                />
                <PrimeButton
                  label="Delete"
                  severity="danger"
                  outlined
                  size="small"
                  @click="deleteProduct(data)"
                />
              </div>
            </template> </Column
          ><template #expansion="{ data }">
            <div class="product-expanded">
              <div class="product-expanded__header">
                <h3>{{ data.name }} tags</h3>
                <PrimeButton
                  label="Add tag"
                  size="small"
                  @click="addTag(data)"
                />
              </div>
              <DataTable
                :value="data.tags ?? []"
                class="nested-tags-table"
                size="small"
              >
                <Column field="name" header="Name" />
                <Column field="slug" header="Slug" />
                <Column field="sort_order" header="Order" />
                <Column header="Active"
                  ><template #body="{ data: tag }">
                    <ToggleSwitch
                      v-model="tag.is_active"
                      :aria-label="`Toggle ${tag.name}`"
                      @change="toggleTag(tag)"
                    />
                  </template>
                </Column>
                <Column header="Actions"
                  ><template #body="{ data: tag }">
                    <div class="row-actions">
                      <PrimeButton
                        label="Edit"
                        severity="secondary"
                        outlined
                        size="small"
                        @click="editTag(tag)"
                      />
                      <PrimeButton
                        label="Delete"
                        severity="danger"
                        outlined
                        size="small"
                        @click="deleteTag(tag)"
                      />
                    </div>
                  </template> </Column
                ><template #empty
                  ><span class="muted">No tags found.</span></template
                >
              </DataTable>
            </div>
          </template>
        </DataTable>
        <EntityListFooter
          :page="page"
          :per-page="perPage"
          :total="meta.total"
          :total-pages="meta.total_pages"
          :from="meta.from"
          :to="meta.to"
          :loading="loading"
          @page="changePage"
          @per-page="changePerPage"
        />
      </template>
    </Card>
    <Dialog
      v-model:visible="productOpen"
      modal
      :header="editingProduct ? 'Edit product' : 'Create product'"
      :style="{ width: 'min(620px,calc(100vw - 32px))' }"
    >
      <form class="role-form" @submit.prevent="saveProduct">
        <label class="field"
          ><span>Name</span>
          <InputText v-model="productForm.name" required fluid /> </label
        ><label class="field"
          ><span>Description</span
          ><Textarea v-model="productForm.description" rows="4" fluid /></label
        ><label class="field"
          ><span>Sort order</span>
          <InputNumber
            v-model="productForm.sort_order"
            :min="0"
            fluid
          /> </label
        ><label class="switch-row">
          <ToggleSwitch v-model="productForm.is_active" /> Active
        </label>
        <div class="form-actions">
          <PrimeButton
            type="button"
            label="Cancel"
            severity="secondary"
            outlined
            @click="productOpen = false"
          />
          <PrimeButton type="submit" label="Save product" :loading="saving" />
        </div>
      </form>
    </Dialog>
    <Dialog
      v-model:visible="tagOpen"
      modal
      :header="editingTag ? 'Edit product tag' : 'Create product tag'"
      :style="{ width: 'min(620px,calc(100vw - 32px))' }"
    >
      <form class="role-form" @submit.prevent="saveTag">
        <label class="field"
          ><span>Name</span>
          <InputText v-model="tagForm.name" required fluid /> </label
        ><label class="field"
          ><span>Sort order</span>
          <InputNumber v-model="tagForm.sort_order" :min="0" fluid /> </label
        ><label class="switch-row">
          <ToggleSwitch v-model="tagForm.is_active" /> Active
        </label>
        <div class="form-actions">
          <PrimeButton
            type="button"
            label="Cancel"
            severity="secondary"
            outlined
            @click="tagOpen = false"
          />
          <PrimeButton type="submit" label="Save tag" :loading="tagSaving" />
        </div>
      </form>
    </Dialog>
  </section>
</template>
