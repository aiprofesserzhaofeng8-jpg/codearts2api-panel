<script setup lang="ts">
const projectLogo = "/favicon.svg";
</script>
<template>
  <div class="brand">
    <span class="brand-mark"><img :src="projectLogo" alt="" width="32" height="32"></span>
    <div class="brand-text"><span class="brand-name">CodeArts2API</span><slot /></div>
  </div>
</template>
