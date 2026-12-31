<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { api, enc, authorizationTarget, ApiError, type Client, type Provider } from '../api'
import Button from './ui/button/Button.vue'
import Badge from './ui/badge/Badge.vue'
import Card from './ui/card/Card.vue'
const props = defineProps<{
  client: Client
  lang: 'en' | 'es'
  providers: Provider[]
  sessionVersion: number
  busy: boolean
}>()
const emit = defineEmits<{ fail: [e: unknown]; reload: [] }>()
const tr = (en: string, es: string) => (props.lang === 'en' ? en : es)
const pick = ref('')
const acknowledged = ref(false)
const password = ref('')
const saving = ref(false)
const refused = ref(false)
const now = ref(Date.now())
const timer = setInterval(() => (now.value = Date.now()), 5000)
let generation = 0
function clear() {
  generation++
  pick.value = ''
  acknowledged.value = false
  password.value = ''
  saving.value = false
  refused.value = false
}
watch(() => [props.providers, props.sessionVersion], clear)
onBeforeUnmount(() => {
  clearInterval(timer)
  clear()
})
function select(p: string) {
  clear()
  pick.value = p
}
async function send(p: Provider) {
  const session = props.client.session
  if (props.busy || saving.value || !session || p.linked) return
  const confirmation = p.pending
  if (
    confirmation
      ? !acknowledged.value || confirmation.expires * 1000 <= Date.now()
      : !password.value || pick.value !== p.provider
  )
    return
  const token = generation
  const body = JSON.stringify(
    confirmation ? { confirmation_id: confirmation.confirmation_id } : { password: password.value },
  )
  password.value = ''
  refused.value = false
  saving.value = true
  try {
    // Passwords and one-time confirmations must never enter the POST replay cache.
    const answer = await props.client.request<{ authorization_url: string; linked: boolean }>(
      `${api}/auth/link/${enc(p.provider)}/${confirmation ? 'confirm' : 'start'}`,
      { method: 'POST', body, headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': session.csrf } },
    )
    if (generation !== token || session !== props.client.session) return
    if (confirmation && answer.linked) {
      clear()
      emit('reload')
    } else if (!confirmation)
      location.assign(authorizationTarget(p.provider, answer.authorization_url, location.origin))
    else throw new Error('Link not confirmed')
  } catch (e) {
    if (generation !== token) return
    if (!confirmation && e instanceof ApiError && e.code === 'link_not_started' && props.client.session === session)
      refused.value = true
    else emit('fail', e)
  } finally {
    if (generation === token) saving.value = false
  }
}
</script>
<template>
  <Card>
    <div class="section-title">
      <h2>{{ tr('Sign-in methods', 'Métodos de acceso') }}</h2>
      <Button :disabled="saving || busy" @click="emit('reload')">{{
        tr('Refresh methods', 'Actualizar métodos')
      }}</Button>
    </div>
    <p class="muted">
      {{
        tr(
          'Password is available. Linking an identity allows sign-in only. Tracker access and workers have separate permissions.',
          'Puedes usar tu contraseña. Vincular una identidad permite iniciar sesión. Los permisos de gestores y workers se otorgan por separado.',
        )
      }}
    </p>
    <p v-if="!providers.length">
      {{
        tr(
          'No external sign-in provider is configured.',
          'No hay proveedores de acceso externos configurados.',
        )
      }}
    </p>
    <div v-for="p in providers" :key="p.provider" class="stack provider">
      <div class="section-title">
        <strong>{{
          p.provider === 'github'
            ? 'GitHub · OAuth'
            : p.provider === 'google'
              ? 'Google · OIDC'
              : 'Microsoft · OIDC'
        }}</strong>
        <Badge v-if="p.linked" tone="success">{{ tr('Linked', 'Vinculada') }}</Badge>
        <Button
          v-else-if="!p.pending && pick !== p.provider"
          :disabled="saving || busy"
          @click="select(p.provider)"
          >{{ tr('Link identity', 'Vincular identidad') }}</Button
        >
      </div>
      <form v-if="p.pending && !p.linked" @submit.prevent="send(p)" class="stack">
        <label class="checkbox"
          ><input v-model="acknowledged" type="checkbox" required :disabled="saving || busy" />
          {{ tr('I verified that the account ending in', 'Verifiqué que la cuenta terminada en') }}
          <code>{{ p.pending.subject_hint }}</code> {{ tr('is mine.', 'es mía.') }}</label
        >
        <span v-if="p.pending.expires * 1000 <= now" role="status">{{
          tr(
            'This request expired. Refresh to start again.',
            'La solicitud caducó. Actualiza para empezar otra vez.',
          )
        }}</span>
        <Button
          type="submit"
          variant="primary"
          :disabled="saving || busy || !acknowledged || p.pending.expires * 1000 <= now"
          >{{ tr('Confirm identity', 'Confirmar identidad') }}</Button
        >
      </form>
      <form v-else-if="pick === p.provider && !p.linked" @submit.prevent="send(p)" class="stack">
        <label
          >{{ tr('Current Minka password', 'Contraseña actual de Minka')
          }}<input
            required
            type="password"
            v-model="password"
            autocomplete="current-password"
            maxlength="1024"
            @input="refused = false"
            :disabled="saving || busy"
        /></label>
        <p v-if="refused" role="alert" class="alert danger">
          {{ tr(
            'Your Minka session is still active. Linking did not start. Use the local Minka password and keep provider credentials private.',
            'Tu sesión de Minka sigue activa. La vinculación no se inició. Usa la contraseña local de Minka y conserva en privado las claves del proveedor.',
          ) }}
        </p>
        <div class="inline-form">
          <Button type="submit" variant="primary" :disabled="saving || busy || !password">{{
            tr('Continue to provider', 'Continuar al proveedor')
          }}</Button>
          <Button type="button" @click="clear" :disabled="saving || busy">{{
            tr('Cancel', 'Cancelar')
          }}</Button>
        </div>
      </form>
    </div>
  </Card>
</template>
<style scoped>
.provider {
  border-top: 1px solid var(--border);
  padding-top: 1rem;
  margin-top: 1rem;
}
</style>
