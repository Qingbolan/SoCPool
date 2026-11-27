# 控制台视觉系统

2026-12-08，基于现有 React/CSS 升级，保持 API、调度与账本实现不变。

## 参考与应用

- [Linear 2026 界面更新](https://linear.app/now/behind-the-latest-design-refresh)：降低导航视觉权重、统一边界和操作位置。应用为低对比侧栏、紧凑导航、固定位置的环境与主题控件。
- [Vercel Geist Typography](https://vercel.com/geist/typography)：按用途定义标题、标签、正文与等宽数字。应用为 Geist Sans 界面字、Geist Mono 请求标识与代码、tabular 数字，以及可读的辅助文字。
- [Geist Colors](https://vercel.com/geist/colors)：背景、交互、边界和内容分层。应用为成组的语义 CSS tokens；普通内容使用中性色，翠绿用于主要操作与正常状态，失败与警告保留独立语义色。

学习其信息层级与组件一致性，没有复制产品品牌或界面资源。字体来自官方 `geist@1.9.2` 包，按 SIL Open Font License 自托管于 `web/public/fonts`，许可证随项目保留。

## 实现边界

- `web/src/theme.css`：字体和深浅主题语义变量。
- `web/src/style.css`：布局、组件及响应式规则，原有硬编码配色已迁移。
- `web/src/components/Appearance.tsx`：主题初始化、切换和本地偏好持久化；默认深色。
- 图表按实际容器宽度生成坐标，窄屏减少时间刻度，字体不随整张图缩小。
- 提供键盘焦点、跳到正文入口、reduced-motion 和移动端管理入口。

## 本地验证

前端类型检查与生产构建通过。两个现有 Playwright 成员/管理员场景通过，包括详情、实验筛选导出、token 创建撤销。

深浅主题均检查字体实际加载、刷新后偏好保留、桌面与 390px 窄屏无整页横向溢出。主题文字 token 对比度：

| 内容 | 深色 | 浅色 |
|---|---:|---:|
| 主文字 / 面板 | 15.40:1 | 17.02:1 |
| 辅助文字 / 面板 | 6.11:1 | 4.96:1 |
| 主按钮文字 / 按钮背景 | 8.24:1 | 5.18:1 |

该检查针对上述语义色组合，不等同于完整 WCAG 认证。截图与结果位于本机 `artifacts/redesign-*.png`、`artifacts/redesign-checks.json` 和 `artifacts/redesign-browser.txt`。旧性能测试仍对应其原始冻结构建，不能将视觉更新后的二进制 SHA 冒充旧测量构建。

## COM1 小黄鸭登录动画

三只小黄鸭围着电脑追逐发光的小虫。故事取材于 [NUS Computing 的 COM1 小黄鸭活动](https://www.comp.nus.edu.sg/news/nus-computing-students-step-away-from-their-screens-for-wellnus-festival-2026/)，角色、道具和校园夜景均用 Three.js 建模，场景为原创演绎。

登录页按需加载 Three.js。校园和桌面为预渲染背景，三只小鸭、电脑、萤火虫和像素爱心使用同一台虚拟相机实时渲染。黑豆眼沿脸部曲面移动，保留两点高光。每只鸭根据自己的屏幕位置跟随鼠标或触摸，停留片刻后继续追逐小虫。

点击或轻触耳机鸭、学士帽鸭和背包鸭，分别触发摇摆、鞠躬眨眼和连跳。射线拾取使用实际的角色和电脑模型，电脑挡住的部分不能点中。

表单只向动画传递输入状态和登录结果。聚焦任一凭据输入框时，小鸭停止跟随指针，转身后暂停重绘。切换输入框或点击小鸭时仍保持背身。登录成功时三只鸭依次跃起，电脑盖亮起对勾。凭据错误时小鸭摇头，电脑盖亮起叉号。按回车提交后若仍在输入框内，小鸭背对用户摇头。暂停动画、开启减少动态效果或无法使用 WebGL 时，登录无需等待动画。

`web/animation/` 保存模型和分镜。在 `web` 安装 npm 依赖及 Playwright Chromium 后，运行 `npm run render` 生成 `public/duck-set.webp`、`public/duck-lab.webp` 和 `public/duck-away.webp`。修改场景后重新生成这三张图片，并执行 `npm run build`。启动本地网关后可用 `npx playwright test e2e/story.spec.ts` 验证指针跟随、输入焦点、静帧及各尺寸下的登录控件。
