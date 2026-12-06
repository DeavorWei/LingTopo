import { createRouter, createWebHashHistory, type RouterHistory } from 'vue-router'

// The existing application shell owns the views so its canvas stays mounted
// across workspace modules. Router records own addresses and history only.
const shellRoute = { render: () => null }

export function createAppRouter(history: RouterHistory = createWebHashHistory()) {
  return createRouter({
    history,
    routes: [
      { path: '/', redirect: '/projects' },
      { path: '/projects', name: 'projects', component: shellRoute },
      { path: '/projects/:projectId', redirect: to => ({ path: `/projects/${encodeURIComponent(String(to.params.projectId))}/topology`, query: to.query }) },
      { path: '/projects/:projectId/:view', name: 'workspace', component: shellRoute },
      { path: '/:pathMatch(.*)*', redirect: '/projects' }
    ]
  })
}
