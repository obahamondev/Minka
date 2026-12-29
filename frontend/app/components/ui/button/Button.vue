<script setup lang="ts">
withDefaults(defineProps<{variant?: 'primary'|'outline'|'ghost'|'danger', size?: 'sm'|'md', type?: 'button'|'submit', disabled?: boolean}>(),{variant:'outline',size:'md',type:'button',disabled:false})
</script>
<template><button :type="type" :disabled="disabled" :class="['button',`button-${variant}`,`button-${size}`]"><slot /></button></template>
