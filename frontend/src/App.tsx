import { useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { BrowserRouter, NavLink, Routes, Route, useSearchParams, useLocation, useNavigate } from 'react-router';
import { Button } from '@protohub/ui';
import { GitBranch, MessageSquare, SlidersHorizontal, PanelLeftClose, PanelLeftOpen, LoaderCircle, Plus, LayoutGrid } from 'lucide-react';
import { ApiContext, ProjectContext, isLoggedInMe, loadSort, saveSort, scopeState, sortCases, useMe, useStateData, type CaseSort, type SortGroup } from './api';
import { ProjectDialog, ProjectSwitcher } from './features/Projects';
import { AccountFooter } from './features/Account';
import { PptxRender } from './features/PptxRender';
import { Comparison, keepVersions } from './features/Comparison';
import { RunsPage } from './features/Runs';
import { LightTable } from './features/LightTable';
import { IterationPage } from './features/Iteration';
import { EvaluationSettings } from './features/Settings';
import { CaseDialog, ErrorMessage, RunDialog } from './components';
import { CasePickerSheet } from './features/BottomSheet';

const client = new QueryClient({ defaultOptions: { queries: { retry: 1 } } });

export function SkillEvalApp({ apiBase = '/api', basename = '/' }: { apiBase?: string; basename?: string }) {
  return (
    <ApiContext.Provider value={apiBase}>
      <QueryClientProvider client={client}>
        <BrowserRouter basename={basename}>
          <Workspace/>
        </BrowserRouter>
      </QueryClientProvider>
    </ApiContext.Provider>
  );
}

function Workspace() {
  const apiBase = useContext(ApiContext);
  const [search, setSearch] = useSearchParams();
  const pathname = useLocation().pathname;
  const comparing = pathname === '/compare';
  const home = pathname === '/';
  const rendering = pathname === '/render';
  const [storedProject, setStoredProject] = useState(() => localStorage.getItem('skill-eval-project') ?? '');
  const urlProject = search.get('project') ?? '';
  const urlCase = search.get('case') ?? '';
  const [requestedProject, setRequestedProject] = useState(() => urlProject || (!urlCase ? (localStorage.getItem('skill-eval-project') ?? '') : ''));
  const initialCaseOnly = useRef(urlProject ? '' : urlCase).current;
  const queryProject = urlProject || requestedProject;
  const { data: raw, error } = useStateData({
    project: queryProject,
    caseId: queryProject ? '' : initialCaseOnly,
    projectOnly: true,
  });
  const { data: me } = useMe();
  const [run, setRun] = useState(false);
  const [navOpen, setNavOpen] = useState(true);
  const [mobileNav, setMobileNav] = useState(false);
  const [casePickerOpen, setCasePickerOpen] = useState(false);
  const [newCase, setNewCase] = useState(false);
  const [newProject, setNewProject] = useState(false);
  const navigate = useNavigate();

  const caseProject = raw?.cases.find(c => c.id === search.get('case'))?.projectId;
  const project = raw && (
    raw.projects.find(p => p.id === urlProject) ??
    raw.projects.find(p => p.id === caseProject) ??
    raw.projects.find(p => p.id === storedProject) ??
    raw.projects[0]
  );
  useEffect(() => {
    if (project && project.id !== storedProject) {
      localStorage.setItem('skill-eval-project', project.id);
      setStoredProject(project.id);
    }
  }, [project?.id]);

  const switchProject = useCallback((id: string) => {
    localStorage.setItem('skill-eval-project', id);
    setStoredProject(id);
    setRequestedProject(id);
    setMobileNav(false);
    navigate(`/?project=${encodeURIComponent(id)}`);
  }, [navigate]);

  const state = useMemo(() => (raw && project ? scopeState(raw, project) : undefined), [raw, project]);
  const [sorts, setSorts] = useState(() => ({ cases: loadSort('cases'), runs: loadSort('runs') }));
  const caseSort = sorts.cases;
  const changeSort = useCallback((group: SortGroup, sort: CaseSort) => {
    saveSort(group, sort);
    setSorts(s => ({ ...s, [group]: sort }));
  }, []);
  const openRunDialog = useCallback(() => setRun(true), []);
  const openCasePicker = useCallback(() => setCasePickerOpen(true), []);

  const cases = useMemo(() => (state ? sortCases(state, caseSort) : []), [state, caseSort]);
  const runCountByCase = useMemo(() => {
    const counts = new Map<string, number>();
    if (state) {
      for (const r of state.runs) counts.set(r.caseId, (counts.get(r.caseId) ?? 0) + 1);
    }
    return counts;
  }, [state]);

  const currentCase = cases.find(c => c.id === search.get('case')) ?? cases[0];
  const allCases = search.get('case') === 'all';
  const caseLimit = 10;
  const [expandCases, setShowAllCases] = useState(false);
  const showAllCases = expandCases || cases.findIndex(c => c.id === search.get('case')) >= caseLimit;

  const navBefore = useRef(true);
  useEffect(() => {
    if (comparing) {
      navBefore.current = navOpen;
      setNavOpen(false);
    } else {
      setNavOpen(navBefore.current);
    }
  }, [comparing]);

  const isOwner = me?.role === 'owner';
  const isGuest = !isOwner;
  const isLoggedIn = isLoggedInMe(me);
  const isTeam = me?.profile === 'team';
  const canCreateProject = isOwner || (isTeam && me?.role === 'member');
  const canCreateCase = isOwner || (isTeam && me?.role === 'member');
  const canShareProject = Boolean(isTeam && project && (isOwner || (project.creatorId && project.creatorId === me?.openId)));
  useEffect(() => {
    const cls = document.documentElement.classList;
    cls.toggle('role-guest', isGuest);
    cls.toggle('profile-team', isTeam);
    return () => {
      cls.remove('role-guest', 'profile-team');
    };
  }, [isGuest, isTeam]);

  if (raw && !project) {
    return (
      <div className="app-loading">
        <h1>还没有你能看的项目</h1>
        <p className="muted">{canCreateProject ? '你可以新建自己的项目，或等待同事分享项目。' : '请联系平台管理员开放项目。'}</p>
        {canCreateProject && (
          <Button onClick={() => setNewProject(true)}>
            <Plus size={16}/>新建项目
          </Button>
        )}
        {me && <AccountFooter me={me}/>}
        {canCreateProject && newProject && <ProjectDialog close={() => setNewProject(false)} created={switchProject}/>}
      </div>
    );
  }
  if (!state || !project || !raw) {
    return (
      <div className="app-loading">
        <h1>Skill 评测</h1>
        {error ? (
          <ErrorMessage error={error.message}/>
        ) : (
          <p>
            <LoaderCircle className="spin" size={18}/>正在载入工作台…
          </p>
        )}
      </div>
    );
  }

  const stepCase = (delta: number) => {
    const next = cases[cases.findIndex(c => c.id === currentCase?.id) + delta];
    if (next) setSearch(keepVersions(state, search, next.id));
  };
  const pending = state.proposals.filter(p => p.status === 'pending').length;
  const reopen = (
    <Button className="desktop-nav-toggle" variant="ghost" size="icon" aria-label="展开导航" onClick={() => setNavOpen(true)}>
      <PanelLeftOpen size={18}/>
    </Button>
  );

  const compareNavToggle = (
    <>
      <Button className="mobile-nav-toggle" variant="ghost" size="icon" aria-label="打开工作台导航" onClick={() => setMobileNav(true)}>
        <PanelLeftOpen size={18}/>
      </Button>
      {!navOpen && reopen}
    </>
  );

  const projectUrl = (caseVal?: string) => {
    const p = new URLSearchParams({ project: project.id });
    if (caseVal) p.set('case', caseVal);
    return `/?${p.toString()}`;
  };
  const homeUrl = allCases ? projectUrl('all') : currentCase ? projectUrl(currentCase.id) : projectUrl();
  const lightTableKey = `${project.id}:${allCases ? 'all' : currentCase?.id ?? ''}`;
  const gateWorkflow = (page: ReactNode) => {
    if (!me) return null;
    if (isLoggedIn) return page;
    return (
      <div className="empty-page">
        <h1>登录后可查看</h1>
        <NavLink to="/">回到首页</NavLink>
      </div>
    );
  };

  return (
    <ProjectContext.Provider value={project.id}>
      <div className={`app-shell ${navOpen ? '' : 'nav-collapsed'} ${comparing ? 'is-comparing' : ''} ${isGuest ? 'role-guest' : ''} ${isTeam ? 'profile-team' : ''}`}>
        {mobileNav && <button className="nav-backdrop" aria-label="关闭导航遮罩" onClick={() => setMobileNav(false)}/>}
        <aside className={`sidebar ${mobileNav ? 'mobile-nav-open' : ''}`}>
          <div className="brand">
            <ProjectSwitcher projects={raw.projects} current={project} onSwitch={switchProject} locked={!isLoggedIn} canCreate={canCreateProject} canShare={canShareProject} isTeam={isTeam}/>
            <Button
              variant="ghost"
              size="icon"
              aria-label="收起导航"
              onClick={() => {
                setNavOpen(false);
                setMobileNav(false);
              }}
            >
              <PanelLeftClose size={16}/>
            </Button>
          </div>
          <div onClick={() => setMobileNav(false)}>
            <div className="nav-label nav-label-action">
              用例
              {canCreateCase && (
                <button type="button" aria-label="新建用例" title="新建用例" onClick={() => setNewCase(true)}>
                  <Plus size={15}/>
                </button>
              )}
            </div>
            <nav aria-label="用例" className="case-nav">
              {cases.length > 1 && (
                <NavLink to={projectUrl('all')} className={() => (home && allCases ? 'active' : '')}>
                  <span className="nav-text">全部</span>
                  <span className="nav-count">{state.runs.length}</span>
                </NavLink>
              )}
              {(showAllCases || cases.length <= caseLimit + 1 ? cases : cases.slice(0, caseLimit)).map(c => (
                <NavLink key={c.id} to={projectUrl(c.id)} className={() => ((home || comparing) && !allCases && currentCase?.id === c.id ? 'active' : '')} title={c.name}>
                  <span className="nav-text">{c.name}</span>
                  <span className="nav-count">{runCountByCase.get(c.id) ?? 0}</span>
                </NavLink>
              ))}
              {cases.length > caseLimit + 1 && (
                <button
                  type="button"
                  className="nav-more"
                  aria-expanded={showAllCases}
                  onClick={e => {
                    e.stopPropagation();
                    setShowAllCases(!showAllCases);
                  }}
                >
                  {showAllCases ? '收起' : `查看全部 ${cases.length} 个`}
                </button>
              )}
            </nav>
            <div className="nav-label">工作流</div>
            <nav aria-label="工作流">
              <NavLink to="/iterations">
                <MessageSquare size={16}/>改进{isLoggedIn && pending > 0 && <span className="nav-count">{pending}</span>}
              </NavLink>
              <NavLink to="/runs">
                <GitBranch size={16}/>版本
              </NavLink>
              <NavLink className="owner-only" to="/settings">
                <SlidersHorizontal size={16}/>设置
              </NavLink>
            </nav>
          </div>
          {me && <AccountFooter me={me}/>}
        </aside>

        <main className="app-main">
          {/* 平板窄屏保留精简顶栏；手机端由各页面原生单行顶栏 + 底部 Tab Bar 接管，彻底消除双层顶栏 */}
          {!comparing && (
            <header className="topbar mobile-bar tablet-only-bar">
              <Button className="mobile-nav-toggle" variant="ghost" size="icon" aria-label="打开工作台导航" onClick={() => setMobileNav(true)}>
                <PanelLeftOpen size={18}/>
              </Button>
              <ProjectSwitcher projects={raw.projects} current={project} onSwitch={switchProject} locked={!isLoggedIn} canCreate={canCreateProject} canShare={canShareProject} isTeam={isTeam}/>
            </header>
          )}
          {!comparing && !navOpen && <div className="nav-reopen">{reopen}</div>}

          {/* 看片台保活：切换底部菜单或从对比页返回时瞬时恢复 DOM、已解码缩略图与滚动位置 */}
          {!rendering && currentCase && (
            <LightTable
              key={lightTableKey}
              active={home}
              state={state}
              caseId={allCases ? 'all' : currentCase.id}
              projectName={project.name}
              sorts={sorts}
              onSort={changeSort}
              onNewRun={openRunDialog}
              onOpenCasePicker={openCasePicker}
            />
          )}

          <Routes>
            <Route path="/render" element={<PptxRender/>}/>
            <Route
              path="/"
              element={
                currentCase ? null : (
                  <div className="empty-page">
                    <h1>还没有用例</h1>
                    {canCreateCase && (
                      <>
                        <p className="muted">先写一个要交给 skill 的需求，再在版本页登记要测的 skill。</p>
                        <Button onClick={() => setNewCase(true)}>
                          <Plus size={16}/>新建用例
                        </Button>
                      </>
                    )}
                  </div>
                )
              }
            />
            <Route
              path="/compare"
              element={
                currentCase && (
                  <Comparison
                    key={currentCase.id}
                    state={state}
                    caseId={currentCase.id}
                    cases={cases}
                    runSort={sorts.runs}
                    onStepCase={stepCase}
                    onSelectCase={v => setSearch(keepVersions(state, search, v))}
                    navToggle={compareNavToggle}
                  />
                )
              }
            />
            <Route path="/runs" element={gateWorkflow(<RunsPage state={state} projectName={project.name} onSwitchProject={openCasePicker}/>)}/>
            <Route path="/iterations" element={gateWorkflow(<IterationPage state={state} projectName={project.name} onSwitchProject={openCasePicker}/>)}/>
            <Route
              path="/settings"
              element={
                isOwner ? (
                  <EvaluationSettings state={state} projectName={project.name} onSwitchProject={openCasePicker}/>
                ) : (
                  <div className="empty-page">
                    <h1>仅管理员可访问设置</h1>
                    <NavLink to="/">回到首页</NavLink>
                  </div>
                )
              }
            />
            <Route
              path="*"
              element={
                <div className="empty-page">
                  <h1>没有这个页面</h1>
                  <NavLink to="/">回到首页</NavLink>
                </div>
              }
            />
          </Routes>
        </main>

        {/* iOS 原生底部标签栏（仅移动端且非对比页显示） */}
        {!comparing && (
          <nav className="ios-tabbar" aria-label="主导航">
            <NavLink to={homeUrl} end className={() => (home ? 'active' : '')}>
              <LayoutGrid size={20}/>
              <span>看片台</span>
            </NavLink>
            <NavLink to="/iterations" className={({ isActive }) => (isActive ? 'active' : '')}>
              <span className="ios-tab-icon">
                <MessageSquare size={20}/>
                {isLoggedIn && pending > 0 && <em className="ios-tab-badge">{pending}</em>}
              </span>
              <span>改进</span>
            </NavLink>
            <NavLink to="/runs" className={({ isActive }) => (isActive ? 'active' : '')}>
              <GitBranch size={20}/>
              <span>版本</span>
            </NavLink>
            <NavLink to="/settings" className={({ isActive }) => `owner-only ${isActive ? 'active' : ''}`}>
              <SlidersHorizontal size={20}/>
              <span>设置</span>
            </NavLink>
          </nav>
        )}

        <CasePickerSheet
          open={casePickerOpen}
          onClose={() => setCasePickerOpen(false)}
          projects={raw.projects}
          currentProject={project}
          onSwitchProject={switchProject}
          cases={cases}
          state={state}
          runCountByCase={runCountByCase}
          currentCaseId={currentCase?.id}
          allCases={allCases}
          onSelectCase={id => navigate(projectUrl(id))}
          onNewCase={canCreateCase ? () => setNewCase(true) : undefined}
          canSwitchProject={isLoggedIn}
        />

        {canCreateCase && newCase && <CaseDialog close={() => setNewCase(false)} created={id => navigate(projectUrl(id))}/>}
        {run && currentCase && <RunDialog state={state} caseId={currentCase.id} close={() => setRun(false)}/>}
      </div>
    </ProjectContext.Provider>
  );
}
