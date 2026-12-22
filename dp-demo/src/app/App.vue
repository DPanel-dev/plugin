<script setup>
import { onMounted, ref } from "vue";
import FeatureDemo from "./FeatureDemo.vue";
import ContainerList from "./ContainerList.vue";

const menu = ref("参数");
const config = ref({});
const loading = ref(true);
const error = ref("");

const fields = [
  { key: "DISPLAY_TITLE", label: "展示标题" },
  { key: "DISPLAY_MESSAGE", label: "展示内容" },
  { key: "DISPLAY_COUNT", label: "示例数字" },
  { key: "DISPLAY_MODE", label: "显示模式" },
  { key: "DISPLAY_TAGS", label: "标签" },
  { key: "DISPLAY_COLOR", label: "主题颜色" },
  { key: "START_AT", label: "开始时间" },
  { key: "DISPLAY_NOTE", label: "外观备注" },
];

async function loadConfig() {
  loading.value = true;
  error.value = "";
  try {
    const apiUrl = new URL("../api/test", import.meta.url);
    const response = await fetch(apiUrl, { cache: "no-store" });
    if (!response.ok) throw new Error(`HTTP ${response.status}`);
    config.value = await response.json();
  } catch (cause) {
    error.value = `读取配置失败：${cause.message}`;
  } finally {
    loading.value = false;
  }
}

onMounted(loadConfig);
</script>

<template>
  <main>
    <header>
      <h1>DPanel 插件示例</h1>
      <nav aria-label="示例菜单">
        <button v-for="item in ['参数', '功能', '接口']" :key="item"
          :aria-pressed="menu === item" @click="menu = item">{{ item }}</button>
      </nav>
    </header>
    <template v-if="menu === '参数'">
      <p v-if="loading">正在加载配置…</p>
      <p v-else-if="error" class="error" role="alert">{{ error }} <button @click="loadConfig">重试</button></p>
      <dl v-else>
        <div v-for="field in fields" :key="field.key">
          <dt>{{ field.label }}</dt>
          <dd>{{ config[field.key] || "（未填写）" }}</dd>
        </div>
      </dl>
    </template>
    <FeatureDemo v-else-if="menu === '功能'" />
    <ContainerList v-else />
  </main>
</template>
