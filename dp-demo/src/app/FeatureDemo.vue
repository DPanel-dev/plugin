<script setup>
import { ref } from "vue";
import dpanel from "@dpanel-dev/plugin-sdk";

const text = "Hello, DPanel!";
const busy = ref(false);
const result = ref("");
const error = ref("");

async function run(action) {
  busy.value = true;
  result.value = "";
  error.value = "";
  try {
    if (action === "runtime") {
      const { environment } = await dpanel.runtime.getInfo();
      result.value = `运行环境：${environment}`;
    } else if (action === "copy") {
      await dpanel.clipboard.writeText(text);
      result.value = "已复制示例文本。";
    } else {
      await dpanel.file.download({
        filename: "dp-demo.txt",
        data: new Blob([text], { type: "text/plain;charset=utf-8" }),
      });
      result.value = "已发起下载，请查看浏览器下载记录。";
    }
  } catch (cause) {
    error.value = `操作失败：${cause.message}`;
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <p>示例文本：{{ text }}</p>
  <div class="actions">
    <button :disabled="busy" @click="run('runtime')">获取运行环境</button>
    <button :disabled="busy" @click="run('copy')">复制文本</button>
    <button :disabled="busy" @click="run('download')">下载文件</button>
  </div>
  <p v-if="error" class="error" role="alert">{{ error }}</p>
  <p v-else role="status">{{ busy ? "正在执行…" : result }}</p>
</template>
