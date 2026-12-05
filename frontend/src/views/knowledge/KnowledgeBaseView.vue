<script setup lang="ts">
import Card from "primevue/card";
import Tag from "primevue/tag";

type KnowledgeLink = { label: string; url: string };
type KnowledgeCategory = {
  title: string;
  icon: string;
  description: string;
  links: KnowledgeLink[];
};
const categories: KnowledgeCategory[] = [
  {
    title: "Panels",
    icon: "pi pi-th-large",
    description: "Administrative and operational panels",
    links: [
      { label: "Amber Gate", url: "" },
      { label: "Willow Desk", url: "" },
      { label: "Cobalt Window", url: "" },
      { label: "Maple Hall", url: "" },
      { label: "Ivory Shelf", url: "" },
    ],
  },
  {
    title: "Incident",
    icon: "pi pi-exclamation-triangle",
    description: "Incident response and on-call resources",
    links: [
      { label: "Silver Bell", url: "" },
      { label: "Cedar Log", url: "" },
      { label: "Moonlit Cove", url: "" },
      { label: "Fern Room", url: "" },
      { label: "Quartz Beacon", url: "" },
      { label: "Moss Trail", url: "" },
      { label: "Copper Kite", url: "" },
    ],
  },
  {
    title: "Monitorings",
    icon: "pi pi-chart-line",
    description: "Infrastructure and service monitoring",
    links: [
      { label: "Indigo Peak", url: "" },
      { label: "Birch Ridge", url: "" },
      { label: "Coral Reef", url: "" },
      { label: "Golden Finch", url: "" },
      { label: "Sage Field", url: "" },
    ],
  },
  {
    title: "Git Projects",
    icon: "pi pi-code",
    description: "Internal repositories and support projects",
    links: [
      { label: "Paper Lantern", url: "" },
      { label: "Velvet Comet", url: "" },
      { label: "Marble Fox", url: "" },
      { label: "Cloud Finch", url: "" },
    ],
  },
  {
    title: "Tools",
    icon: "pi pi-wrench",
    description: "External diagnostic and analysis tools",
    links: [
      { label: "Lemon Compass", url: "" },
      { label: "Pebble Lens", url: "" },
      { label: "Hazel Key", url: "" },
      { label: "Ocean Dial", url: "" },
      { label: "Plum Clock", url: "" },
      { label: "Mint Prism", url: "" },
    ],
  },
];
</script>
<template>
  <section class="knowledge-page">
    <div class="page-heading">
      <p class="eyebrow">Knowledge</p>
      <h1>Knowledge Base</h1>
    </div>
    <Card class="knowledge-overview-card"
      ><template #content>
        <div class="knowledge-overview">
          <div class="knowledge-overview-icon"><i class="pi pi-book" /></div>
          <div>
            <h2>Operational Knowledge</h2>
            <p>
              Quick access to internal panels, incident resources, monitoring
              dashboards, projects, and operational tools.
            </p>
          </div>
          <Tag :value="`${categories.length} categories`" severity="info" />
        </div>
      </template>
    </Card>
    <div class="prime-knowledge-grid">
      <Card
        v-for="category in categories"
        :key="category.title"
        class="prime-knowledge-card"
        ><template #title>
          <div class="knowledge-card-title">
            <span class="knowledge-card-icon"
              ><i :class="category.icon"
            /></span>
            <div>
              <h2>{{ category.title }}</h2>
              <small>{{ category.description }}</small>
            </div>
          </div> </template
        ><template #content>
          <nav class="knowledge-links" :aria-label="category.title">
            <template v-for="link in category.links" :key="link.label"
              ><a
                v-if="link.url"
                :href="link.url"
                target="_blank"
                rel="noopener noreferrer"
                ><span>{{ link.label }}</span
                ><i class="pi pi-external-link"
              /></a>
              <div v-else class="knowledge-link-coming">
                <span>{{ link.label }}</span>
                <Tag value="Coming soon" severity="secondary" />
              </div>
            </template>
          </nav> </template
      ></Card>
    </div>
  </section>
</template>
