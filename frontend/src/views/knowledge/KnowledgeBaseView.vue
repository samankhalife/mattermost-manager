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
      { label: "Admin User", url: "https://panel.arvancloud.ir/" },
      { label: "Admin Panel", url: "https://admin.arvaninternal.ir/" },
      {
        label: "CDN Kibana",
        url: "https://cdn-logs-kibana.kube.arvaninternal.ir/",
      },
      { label: "Middleware Kibana", url: "https://didban.arvaninternal.ir/" },
      { label: "API Reference", url: "https://www.arvancloud.ir/en/dev/api" },
    ],
  },
  {
    title: "Incident",
    icon: "pi pi-exclamation-triangle",
    description: "Incident response and on-call resources",
    links: [
      {
        label: "Cachet Admin",
        url: "https://www.arvancloudstatus.ir/dashboard",
      },
      {
        label: "Post-Mortem Docs",
        url: "https://docs.arvaninternal.ir/pages/viewpage.action?pageId=147556122",
      },
      {
        label: "Incident Channel",
        url: "https://chat.internal.local/channels/incidents",
      },
      {
        label: "Meet Arvan Internal",
        url: "https://meet.internal.local/war-room",
      },
      {
        label: "Oncalls list Mattermost",
        url: "https://im.arvaninternal.ir/arvancloud/pl/cxz5yypwwprmipxee8cktnogrc",
      },
      {
        label: "Oncalls list Telegram",
        url: "https://t.me/c/1722030716/14348",
      },
      { label: "Incident Templates", url: "" },
    ],
  },
  {
    title: "Monitorings",
    icon: "pi pi-chart-line",
    description: "Infrastructure and service monitoring",
    links: [
      {
        label: "CDN AT Grafana",
        url: "https://monitoring-at.arvaninternal.ir/",
      },
      {
        label: "CDN BA Grafana",
        url: "https://monitoring-thr-bam.arvaninternal.ir/",
      },
      {
        label: "CDN GO Grafana",
        url: "https://monitoring-fra-gth.arvaninternal.ir/",
      },
      { label: "IAAS Grafana", url: "https://grafana.iaas.arvaninternal.ir/" },
      {
        label: "DataCenter Grafana",
        url: "https://grafana-idc.arvaninternal.ir/",
      },
    ],
  },
  {
    title: "Git Projects",
    icon: "pi pi-code",
    description: "Internal repositories and support projects",
    links: [
      { label: "Internal Gitlab", url: "https://git.arvaninternal.ir/" },
      {
        label: "CE Space",
        url: "https://git.arvaninternal.ir/ce-supportservices",
      },
      {
        label: "Noc Scripts",
        url: "https://git.arvaninternal.ir/ce-supportservices/noc-scripts",
      },
      {
        label: "Openstack Cli",
        url: "https://git.arvaninternal.ir/ce-supportservices/openstack-cli",
      },
    ],
  },
  {
    title: "Tools",
    icon: "pi pi-wrench",
    description: "External diagnostic and analysis tools",
    links: [
      { label: "check host", url: "https://check-host.net/" },
      { label: "ping.pe", url: "https://ping.pe/" },
      { label: "intodns", url: "https://intodns.com/" },
      { label: "letsdebug", url: "https://letsdebug.net/" },
      {
        label: "pagespeed",
        url: "https://pagespeed.web.dev/?utm_source=psi&utm_medium=redirect",
      },
      { label: "BGP Map", url: "https://bgpmap.top/" },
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
