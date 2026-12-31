<script setup lang="ts">defineProps<{tone?:string}>()</script>
<template><span class="badge" :class="tone ? 'badge-'+tone : ''"><slot/></span></template>
