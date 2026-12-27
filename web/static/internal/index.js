const search = (searchTerm) => {
  const channels = document.querySelectorAll('.card');

  // Update URL search parameter
  updateUrlParameter('search', searchTerm);

  channels.forEach((channel) => {
    const nameElement = channel.querySelector('.font-bold');
    if (nameElement) {
      const name = nameElement.textContent.toLowerCase();
      channel.style.display = name.includes(searchTerm.toLowerCase()) ? 'block' : 'none';
    }
  });
};

const init = () => {
  const searchInput = safeGetElementById('portexe-search-input');

  // Check for search parameter on page load
  const urlParams = getCurrentUrlParams();
  const searchParam = urlParams.get('search');

  if (searchParam && searchInput) {
    search(searchParam);
    searchInput.value = searchParam;
  }

  if (searchInput) {
    searchInput.addEventListener('keyup', (e) => {
      search(e.target.value);
    });
  }
};

// Call the init function to start the process
init();



const showOTPError = (message) => {
  safeGetElementById("otp-error-message").textContent = message;
  otp_error_modal.showModal(); // skipcq: JS-0125
};

const getLoginPlatform = () => {
  const platformElement = safeGetElementById("login_platform");
  return platformElement ? platformElement.value : "android";
};

const updateLoginPlatformUI = () => {
  const warning = safeGetElementById("ios_platform_warning");
  if (!warning) {
    return;
  }
  if (getLoginPlatform() === "ios") {
    warning.classList.remove("hidden");
  } else {
    warning.classList.add("hidden");
  }
};

window.updateLoginPlatformUI = updateLoginPlatformUI;

const confirmIOSPlatform = () => {
  if (getLoginPlatform() !== "ios") {
    return true;
  }
  const confirmElement = safeGetElementById("ios_platform_confirm");
  if (!confirmElement || !confirmElement.checked) {
    showOTPError("Please confirm that you have a Jio internet connection for Apple HLS.");
    return false;
  }
  return true;
};

const loginOTPClick = () => {
  const numberElement = safeGetElementById("number");
  if (!numberElement) {
    return;
  }

  const number = numberElement.value;
  if (!number) {
    return;
  }
  if (!confirmIOSPlatform()) {
    return;
  }
  const platform = getLoginPlatform();

  postJSON("/login/sendOTP", { number: `+91${number}`, platform })
    .then((data) => {
      if (data.status) {
        verify_otp_modal.showModal(); // skipcq: JS-0125
      } else {
        showOTPError("We couldn’t send the OTP. Check your number and try again.");
      }
    })
    .catch((err) => {
      console.log(err);
      showOTPError("We couldn’t send the OTP. Check your connection and try again.");
    });
};

const loginOTPVerifyClick = () => {
  const elements = safeGetElementsById(["number", "otp"]);
  const { number: numberElement, otp: otpElement } = elements;

  if (!numberElement || !otpElement) {
    return;
  }

  const number = numberElement.value;
  const otp = otpElement.value;
  const platform = getLoginPlatform();

  if (!number || !otp) {
    return;
  }

  postJSON("/login/verifyOTP", { number: `+91${number}`, otp, platform })
    .then((data) => {
      if (data.status) {
        verify_otp_modal.close(); // skipcq: JS-0125
        otp_success_modal.showModal(); // skipcq: JS-0125
      } else {
        showOTPError("The OTP is incorrect or expired. Try again.");
      }
    })
    .catch((err) => {
      console.log(err);
      showOTPError("We couldn’t verify the OTP. Check your connection and try again.");
    });
};


// Auto-open iOS login modal when coming from the "Apple HLS login" button on other pages.
(() => {
  const urlParams = getCurrentUrlParams();
  if (urlParams.get("ios_login") === "1") {
    const modal = safeGetElementById("login_modal");
    const select = safeGetElementById("login_platform");
    if (modal && select && typeof modal.showModal === "function") {
      select.value = "ios";
      if (typeof updateLoginPlatformUI === "function") {
        updateLoginPlatformUI();
      }
      modal.showModal();
    }
  }
})();
