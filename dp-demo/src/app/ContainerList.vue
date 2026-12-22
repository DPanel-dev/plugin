<script setup>
import { onMounted, ref } from "vue";
import dpanel from "@dpanel-dev/plugin-sdk";

const containerList = ref([]);
const loading = ref(true);
const notice = ref("");
const error = ref("");

function containerName(item) {
  return item.Names[0]?.replace(/^\//, "") || item.Id.slice(0, 12);
}

async function loadList() {
  loading.value = true;
  error.value = "";
  try {
    const info = await dpanel.runtime.getInfo();
    if (info.environment === "standalone") {
      notice.value = "请在 DPanel 面板中打开插件以查看容器列表。";
      return;
    }
    if (!info.capabilities.includes("service.v1.getContainerList")) {
      notice.value = "当前面板未提供容器查询接口，或当前用户没有权限。";
      return;
    }
    const { list } = await dpanel.service.v1.getContainerList();
    containerList.value = list;
  } catch (cause) {
    error.value = cause.code === "DENIED" ? "没有权限查看容器列表。" : `查询失败：${cause.message}`;
  } finally {
    loading.value = false;
  }
}

onMounted(loadList);
</script>

<template>
  <h2>容器列表</h2>
  <p v-if="loading">正在加载容器…</p>
  <p v-else-if="notice">{{ notice }}</p>
  <p v-else-if="error" class="error" role="alert">{{ error }} <button @click="loadList">重试</button></p>
  <p v-else-if="!containerList.length">暂无容器</p>
  <table v-else>
    <thead>
      <tr><th>名称</th><th>镜像</th><th>状态</th><th>状态描述</th></tr>
    </thead>
    <tbody>
      <tr v-for="item in containerList" :key="item.Id">
        <td data-label="名称"><span class="text" :title="containerName(item)">{{ containerName(item) }}</span></td>
        <td data-label="镜像"><span class="text" :title="item.Image">{{ item.Image }}</span></td>
        <td data-label="状态"><span class="state" :data-state="item.State">{{ item.State }}</span></td>
        <td data-label="状态描述">{{ item.Status }}</td>
      </tr>
    </tbody>
  </table>
</template>
