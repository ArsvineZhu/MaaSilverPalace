// Maa Support Extension (MSE) 与 @nekosu/maa-checker 工作区配置。
// 无需安装 Node 依赖即可被 VS Code 的 nekosu.maa-support 扩展直接加载。
// 使用说明：
//   1. 先运行一次 `uv run setup-workspace`（或 VS Code 任务「MaaSP: 编译 MSE Agent」），生成 agent/maasp(.exe) 与 dist/gui/maafw；
//   2. 在 MSE 面板中选择资源根目录 `assets/interface.json`，并将 MaaFramework 版本切换至 6.0.x；
//   3. 如需 Go Delve 断点调试 CustomAction / CustomRecognition，可取消下方 vscode.agents 注释，
//      或在本机新建 .vscode/mse_config.json（已加入 .gitignore）：
//      { "agent.debug": { "{PROJECT_DIR}/../agent/maasp": "MaaSP Go Agent (MSE Debug)" } }
export default {
  interfacePath: 'assets/interface.json',
  maaVersion: '6.0.0',
  vscode: {
    // agents: {
    //   '{PROJECT_DIR}/../agent/maasp': 'MaaSP Go Agent (MSE Debug)',
    // },
  },
}
