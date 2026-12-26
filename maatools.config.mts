// Maa Support Extension (MSE) 与 @nekosu/maa-checker 工作区配置。
// 无需安装 Node 依赖即可被 VS Code 的 nekosu.maa-support 扩展直接加载。
export default {
  interfacePath: 'assets/interface.json',
  maaVersion: '6.0.0',
  vscode: {
    // 如需在 MSE 中通过 VS Code Go (Delve) 断点调试 CustomAction / CustomRecognition，
    // 可在本机新建 .vscode/mse_config.json（已加入 .gitignore）：
    // { "agent.debug": { "{PROJECT_DIR}/../agent/maasp": "MaaSP Go Agent (MSE Debug)" } }
  },
}
