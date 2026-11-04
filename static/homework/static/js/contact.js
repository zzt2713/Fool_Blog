/* ==========================================================================
   个人作品集 —— 联系页表单验证
   检查项：姓名 / 邮箱 / 手机号 / 主题 / 留言长度 / 协议勾选
   交互：失焦即校验、输入时清除旧错误、提交时全量校验
   ========================================================================== */
(function () {
  'use strict';

  var form = document.getElementById('contact-form');
  if (!form) return;

  var alertBox = document.querySelector('.form-alert');

  /* ------------------------------------------------------------------------
    校验规则表
    每条规则对应一个字段：如何取错误信息、如何判断是否合法
     ------------------------------------------------------------------------ */
  var rules = {
    name: {
      el: form.querySelector('#name'),
      error: form.querySelector('#name-error'),
      validate: function (value) {
        if (value === '') return '请填写你的姓名';
        if (value.length < 2) return '姓名至少 2 个字';
        if (value.length > 20) return '姓名不能超过 20 个字';
        return '';
      }
    },

    email: {
      el: form.querySelector('#email'),
      error: form.querySelector('#email-error'),
      validate: function (value) {
        if (value === '') return '请填写邮箱地址';
        /* 邮箱正则：本地部分@域名.顶级域，只做基本格式校验 */
        if (!/^[\w.-]+@[\w-]+(\.[\w-]+)+$/.test(value)) return '邮箱格式不正确，例如 name@example.com';
        return '';
      }
    },

    phone: {
      el: form.querySelector('#phone'),
      error: form.querySelector('#phone-error'),
      validate: function (value) {
        /* 手机号选填，留空直接通过 */
        if (value === '') return '';
        /* 中国大陆手机号：1 开头，第二位 3-9，共 11 位 */
        if (!/^1[3-9]\d{9}$/.test(value)) return '请输入 11 位手机号，如 13800138000';
        return '';
      }
    },

    topic: {
      el: form.querySelector('#topic'),
      error: form.querySelector('#topic-error'),
      validate: function (value) {
        if (value === '') return '请选择一个主题';
        return '';
      }
    },

    message: {
      el: form.querySelector('#message'),
      error: form.querySelector('#message-error'),
      validate: function (value) {
        if (value === '') return '请填写留言内容';
        if (value.length < 10) return '留言至少 10 个字，方便我了解你的需求';
        if (value.length > 300) return '留言不能超过 300 个字';
        return '';
      }
    }
  };

  /* ------------------------------------------------------------------------
    显示 / 清除单条错误
     ------------------------------------------------------------------------ */
  function showError(field, message) {
    field.el.classList.remove('is-valid');
    field.el.classList.add('is-invalid');

    if (field.error) {
      /* 前面加一个感叹号图标，视觉上更醒目 */
      field.error.innerHTML = '<i class="fa fa-exclamation-circle"></i>' + message;
      field.error.classList.add('is-shown');
    }
  }

  function showValid(field) {
    field.el.classList.remove('is-invalid');
    /* 只有真的填了内容才给绿色边框，空着的必填项不显示成功态 */
    if (field.el.value.trim() !== '') {
      field.el.classList.add('is-valid');
    }

    if (field.error) {
      field.error.textContent = '';
      field.error.classList.remove('is-shown');
    }
  }

  /* ------------------------------------------------------------------------
    校验单个字段
     ------------------------------------------------------------------------ */
  function checkField(field) {
    var value = field.el.value.trim();
    var message = field.validate(value);

    if (message !== '') {
      showError(field, message);
      return false;
    }

    showValid(field);
    return true;
  }

  /* ------------------------------------------------------------------------
    给每个字段绑事件：失焦校验，输入时清掉旧错误
     ------------------------------------------------------------------------ */
  Object.keys(rules).forEach(function (key) {
    var field = rules[key];
    if (!field.el) return;

    field.el.addEventListener('blur', function () {
      checkField(field);
    });

    field.el.addEventListener('input', function () {
      /* 输入过程中如果之前报过错，就重新判断一次，让提示及时消失 */
      if (field.el.classList.contains('is-invalid')) {
        checkField(field);
      }
    });
  });

  /* ------------------------------------------------------------------------
    留言框字数统计
     ------------------------------------------------------------------------ */
  var messageEl = form.querySelector('#message');
  var charCount = form.querySelector('.char-count');
  var MAX_LEN = 300;

  if (messageEl && charCount) {
    messageEl.addEventListener('input', function () {
      var len = messageEl.value.length;
      charCount.textContent = len + ' / ' + MAX_LEN;
      charCount.classList.toggle('is-over', len > MAX_LEN);
    });
  }

  /* ------------------------------------------------------------------------
    协议勾选
     ------------------------------------------------------------------------ */
  var agree = form.querySelector('#agree');

  function checkAgree() {
    if (!agree || agree.checked) return true;

    agree.focus();
    /* 勾选框太小，直接在上面闪一下红色提示，不用额外的错误行 */
    alertBox.className = 'form-alert is-shown';
    alertBox.style.borderColor = 'rgba(248,113,113,.4)';
    alertBox.style.background = 'rgba(248,113,113,.1)';
    alertBox.style.color = '#fca5a5';
    alertBox.innerHTML = '<i class="fa fa-exclamation-circle"></i>请先阅读并同意隐私条款';

    setTimeout(function () {
      alertBox.className = 'form-alert';
      alertBox.removeAttribute('style');
    }, 2600);

    return false;
  }

  /* ------------------------------------------------------------------------
    提交
     ------------------------------------------------------------------------ */
  form.addEventListener('submit', function (e) {
    e.preventDefault();

    /* 全量校验：每项都跑一遍，把所有错误一次性列出来 */
    var allValid = true;

    Object.keys(rules).forEach(function (key) {
      if (!checkField(rules[key])) {
        allValid = false;
      }
    });

    if (!allValid) {
      /* 滚到第一个出错的字段，手机上友好 */
      var firstInvalid = form.querySelector('.is-invalid');
      if (firstInvalid) {
        firstInvalid.scrollIntoView({ behavior: 'smooth', block: 'center' });
        firstInvalid.focus({ preventScroll: true });
      }
      return;
    }

    if (!checkAgree()) return;

    /* 校验通过：显示成功提示（纯静态页面，没有后端，所以只做前端反馈） */
    if (alertBox) {
      alertBox.className = 'form-alert is-shown';
      alertBox.innerHTML = '<i class="fa fa-check-circle"></i>提交成功，我会尽快通过邮件回复你。';

      setTimeout(function () {
        alertBox.classList.remove('is-shown');
      }, 5000);
    }

    form.reset();

    /* 重置后清掉所有状态色和字数统计 */
    Object.keys(rules).forEach(function (key) {
      var field = rules[key];
      if (!field.el) return;
      field.el.classList.remove('is-valid', 'is-invalid');
      if (field.error) {
        field.error.textContent = '';
        field.error.classList.remove('is-shown');
      }
    });

    if (charCount) {
      charCount.textContent = '0 / ' + MAX_LEN;
      charCount.classList.remove('is-over');
    }
  });
})();
