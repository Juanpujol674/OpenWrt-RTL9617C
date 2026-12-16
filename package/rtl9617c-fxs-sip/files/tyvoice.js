'use strict';
'require view';
'require form';
'require fs';
'require poll';

return view.extend({
	render: function() {
		var m = new form.Map('tyvoice', 'RJ11 SIP（实验）',
			'限深圳电信 IMS，语音 VLAN 46，独占第一个电话口。先关闭 H.248，保持挂机。' +
			'启用前请设置管理密码并使用可信管理连接。保存后凭据以明文写入光猫配置，也可能进入备份。' +
			'注册可能替代其他终端，手动拨号按套餐计费。请保留其他紧急呼叫方式。');
		var s = m.section(form.NamedSection, 'main', 'sip', '线路设置');
		s.addremove = false;
		var o = s.option(form.Flag, 'enabled', '启用并随系统启动');
		o.rmempty = false;
		o = s.option(form.Value, 'number', '深圳固话号码', '0755 加 8 位号码，自动生成带域名的鉴权账号。');
		o.depends('enabled', '1');
		o.rmempty = false;
		o.retain = true;
		o.validate = function(section, value) {
			return /^0755[0-9]{8}$/.test(value) || '请输入含区号的 12 位号码';
		};
		o = s.option(form.Value, 'password', 'IMS 鉴权密码');
		o.depends('enabled', '1');
		o.password = true;
		o.rmempty = false;
		o.retain = true;
		o.validate = function(section, value) {
			return /^[0-9]{8}$/.test(value) || '请输入 8 位数字，保留开头的零';
		};

		var status = E('strong', {}, ['读取中']);
		var labels = {
			STARTING: '正在连接语音网络', REGISTERING: '注册中', REGISTERED: '已注册，待机',
			RINGING: '来电振铃', PICKUP: '接听中', OFF_HOOK: '已摘机',
			CONNECTED: '通话中', H248_ACTIVE: '请先关闭 H.248',
			CHECK_HOOK_OR_MODE: '请挂机并检查自动模式', LINE_BUSY: '电话口被占用',
			VLAN_ALREADY_IN_USE: '语音 VLAN 已占用', NO_DHCP: '语音网络取址失败',
			NO_DNS: '语音 DNS 无响应', INVALID_FIELDS: '请检查号码与鉴权密码',
			RECONNECTING: '语音网络中断，稍后重连', STOPPED: '已停止'
		};
		function refresh() {
			return L.resolveDefault(fs.read('/var/run/tyvoice.state'), '').then(function(v) {
				var key = (v || '').trim();
				status.textContent = labels[key] || key || '未运行';
			});
		}
		poll.add(refresh, 5);
		return Promise.all([m.render(), refresh()]).then(function(result) {
			return E('div', {}, [E('p', {}, ['当前状态　', status]), result[0]]);
		});
	}
});
