const hints: Record<string, [string, string]> = {
  overview: [
    'Follow tickets through seven stages and see what needs attention.',
    'Sigue los tickets en las siete etapas y localiza lo que requiere atención.',
  ],
  board: [
    'Open a ticket or review the impact of a stage change.',
    'Abre un ticket o revisa el impacto de cambiar su etapa.',
  ],
  knowledge: [
    'Explore a design, compare revisions and trace each decision.',
    'Explora un diseño, compara versiones y consulta las decisiones.',
  ],
  threads: [
    'Read public actions and ask a question about a specific revision.',
    'Consulta las acciones públicas y pregunta por una revisión concreta.',
  ],
  monitoring: [
    'Inspect usage, waiting times and the events behind a blocker.',
    'Revisa consumo, tiempos de espera y eventos asociados a un bloqueo.',
  ],
  approvals: [
    'Check the evidence and record an independent decision.',
    'Verifica las evidencias y registra una decisión independiente.',
  ],
  guardrails: [
    'Inspect the limits, checks and approvals required for this project.',
    'Consulta límites, verificaciones y aprobaciones del proyecto.',
  ],
  settings: [
    'Choose your workspace, connect a tracker and set the project policy.',
    'Elige un espacio, conecta el gestor de tickets y define la política del proyecto.',
  ],
}
export function viewHint(view: string, lang: 'es' | 'en') {
  return hints[view]?.[lang === 'es' ? 1 : 0] || ''
}
